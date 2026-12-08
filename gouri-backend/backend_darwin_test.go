//go:build darwin

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
)

func TestRealSystemAndProcessMetricsSchema(t *testing.T) {
	dir := t.TempDir()
	router := ipc.NewRouter()
	backend := NewBackend(nil, dir)
	backend.RegisterAllCommands(router)

	resp := router.Handle(context.Background(), core.InvokeRequest{
		ID:   "req-proc",
		Cmd:  "get_processes",
		Args: json.RawMessage(`{"includeGpu":false,"includePorts":false}`),
	})
	if !resp.OK {
		t.Fatalf("get_processes failed: %s", resp.Error)
	}

	raw, err := json.Marshal(resp.Data)
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}

	var decoded struct {
		PortError *string `json:"port_error"`
		Paused    bool    `json:"paused"`
		Interval  uint64  `json:"interval"`
		Error     *string `json:"error"`
		History   []any   `json:"history"`
		Frame     struct {
			CapturedAt uint64        `json:"captured_at"`
			Sequence   uint64        `json:"sequence"`
			Processes  []ProcessInfo `json:"processes"`
			Stats      SystemStats   `json:"stats"`
			GPUs       []GpuDevice   `json:"gpus"`
		} `json:"frame"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal snapshot: %v", err)
	}

	if decoded.Frame.Sequence != 1 || decoded.Frame.CapturedAt == 0 {
		t.Fatalf("unexpected frame metadata: seq=%d captured_at=%d", decoded.Frame.Sequence, decoded.Frame.CapturedAt)
	}
	if len(decoded.Frame.Processes) < 10 {
		t.Fatalf("expected live processes >= 10, got %d", len(decoded.Frame.Processes))
	}
	if len(decoded.Frame.Stats.CPUUsage) == 0 {
		t.Fatalf("expected per-core cpu_usage slice to be non-empty")
	}
	if decoded.Frame.Stats.MemoryTotal == 0 || decoded.Frame.Stats.MemoryUsed == 0 {
		t.Fatalf("expected real memory stats, got total=%d used=%d", decoded.Frame.Stats.MemoryTotal, decoded.Frame.Stats.MemoryUsed)
	}
	if decoded.Frame.Stats.Uptime == 0 {
		t.Fatalf("expected real uptime > 0")
	}
	if decoded.Frame.Stats.DiskTotalBytes == 0 {
		t.Fatalf("expected real root disk bytes > 0")
	}
	if decoded.Frame.Stats.Details.Identity.Platform != "macos" {
		t.Fatalf("expected platform macos, got %q", decoded.Frame.Stats.Details.Identity.Platform)
	}
	if decoded.Frame.Stats.Details.Identity.CPUModel == nil || *decoded.Frame.Stats.Details.Identity.CPUModel == "" {
		t.Fatalf("expected real cpu_model from sysctl")
	}
	if len(decoded.Frame.Stats.Details.Volumes) == 0 {
		t.Fatalf("expected real mounted volumes")
	}
	if len(decoded.Frame.Stats.Details.Interfaces) == 0 {
		t.Fatalf("expected real network interfaces")
	}
	if len(decoded.History) != 1 {
		t.Fatalf("expected 1 history sample, got %d", len(decoded.History))
	}
	if strings.Contains(string(raw), `"environ":null`) || strings.Contains(string(raw), `"ports":null`) || strings.Contains(string(raw), `"gpus":null`) {
		t.Fatalf("found null for Vec<T> JSON slice field")
	}
	if len(decoded.Frame.GPUs) == 0 {
		t.Fatalf("expected at least 1 real GPU from macOS IOKit IOAccelerator")
	}

	ovResp := router.Handle(context.Background(), core.InvokeRequest{
		ID:   "req-ov",
		Cmd:  "get_overview",
		Args: json.RawMessage(`{}`),
	})
	if !ovResp.OK {
		t.Fatalf("get_overview failed: %s", ovResp.Error)
	}
	ov, ok := ovResp.Data.(Overview)
	if !ok {
		t.Fatalf("unexpected overview type: %T", ovResp.Data)
	}
	if len(ov.Processes) == 0 || len(ov.Processes) > 5 {
		t.Fatalf("expected 1..5 busy processes in overview, got %d", len(ov.Processes))
	}
}

func TestDarwinEnvironNotCappedAndRootPopulated(t *testing.T) {
	if os.Getenv("NEOHTOP_TEST_HELPER_SLEEP") == "1" {
		time.Sleep(15 * time.Second)
		return
	}
	if unsafe.Sizeof(darwinSocketFDInfo{}) != 792 || unsafe.Sizeof(darwinProcTaskAllInfo{}) != 232 || unsafe.Sizeof(darwinRusageInfoV4{}) != 296 || unsafe.Sizeof(darwinProcVnodePathInfo{}) != 2352 {
		t.Fatalf("unexpected Darwin C struct sizes: sock=%d taskall=%d rusage=%d vnode=%d",
			unsafe.Sizeof(darwinSocketFDInfo{}),
			unsafe.Sizeof(darwinProcTaskAllInfo{}),
			unsafe.Sizeof(darwinRusageInfoV4{}),
			unsafe.Sizeof(darwinProcVnodePathInfo{}))
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	cmd := exec.Command(exe, "-test.run=^TestDarwinEnvironNotCappedAndRootPopulated$")
	env := make([]string, 0, 91)
	env = append(env, "NEOHTOP_TEST_HELPER_SLEEP=1")
	for i := 0; i < 90; i++ {
		env = append(env, fmt.Sprintf("NEOHTOP_TEST_ENV_%03d=value_%03d", i, i))
	}
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatalf("start child: %v", err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	// Wait briefly for child process image/environ to settle after exec.
	time.Sleep(100 * time.Millisecond)
	var found *ProcessInfo
	pm := NewProcessMonitor()
	for attempt := 0; attempt < 20; attempt++ {
		procs, err := pm.CollectProcesses()
		if err != nil {
			t.Fatalf("CollectProcesses: %v", err)
		}
		for i := range procs {
			if procs[i].PID == uint32(cmd.Process.Pid) {
				found = &procs[i]
				break
			}
		}
		if found != nil && len(found.Environ) >= 85 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if found == nil {
		t.Fatalf("child PID %d not found in CollectProcesses", cmd.Process.Pid)
	}
	if len(found.Environ) < 85 {
		t.Fatalf("expected >= 85 environ entries (no 64-entry cap), got %d", len(found.Environ))
	}
	if found.Root == "" {
		t.Fatalf("expected Root to be populated for child process, got empty string")
	}
}

func TestDarwinLibprocPorts(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp4: %v", err)
	}
	defer ln.Close()
	port := uint16(ln.Addr().(*net.TCPAddr).Port)

	portsByPID, err := collectPortsByPID()
	if err != nil {
		t.Fatalf("collectPortsByPID: %v", err)
	}
	found := false
	for _, ps := range portsByPID {
		for _, p := range ps {
			if p == port {
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatalf("expected libproc collectPortsByPID to detect listening port %d", port)
	}
}

func TestNativeIconResolutionAndICNS(t *testing.T) {
	if got := outerAppBundle("/Applications/My App.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper"); got != "/Applications/My App.app" {
		t.Fatalf("outerAppBundle = %q", got)
	}
	if got := outerAppBundle("/usr/bin/python3"); got != "" {
		t.Fatalf("expected empty outerAppBundle for CLI binary, got %q", got)
	}

	cache := NewIconCache()
	res := cache.ResolveBatch([]string{
		"/System/Applications/Calculator.app/Contents/MacOS/Calculator",
		"/System/Applications/Calculator.app/Contents/MacOS/Calculator",
	})
	icon := res["/System/Applications/Calculator.app/Contents/MacOS/Calculator"]
	if icon == nil || !strings.HasPrefix(*icon, "data:image/png;base64,") {
		t.Fatalf("expected real base64 PNG data URL for macOS app bundle, got %v", icon)
	}

	// Verify pure-Go .icns PNG extraction path.
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	var icns bytes.Buffer
	icns.WriteString("icns")
	_ = binary.Write(&icns, binary.BigEndian, uint32(8+8+pngBuf.Len()))
	icns.WriteString("icp6")
	_ = binary.Write(&icns, binary.BigEndian, uint32(8+pngBuf.Len()))
	icns.Write(pngBuf.Bytes())

	extracted := extractBestPNGFromICNS(icns.Bytes())
	if !bytes.Equal(extracted, pngBuf.Bytes()) {
		t.Fatalf("extractBestPNGFromICNS mismatch: got %d bytes, want %d", len(extracted), pngBuf.Len())
	}
}
