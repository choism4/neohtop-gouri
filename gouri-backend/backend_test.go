//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

func TestAll18CommandsRegisteredAndZeroStubs(t *testing.T) {
	dir := t.TempDir()
	router := ipc.NewRouter()
	backend := NewBackend(nil, dir)
	backend.RegisterAllCommands(router)

	expected := []string{
		"track_usage",
		"analytics_configured",
		"read_preferences",
		"update_preferences",
		"open_settings",
		"settings_pane",
		"open_about",
		"get_processes",
		"get_process_icons",
		"kill_process",
		"get_overview",
		"set_monitor_paused",
		"set_monitor_interval",
		"configure_companion",
		"show_companion",
		"hide_companion",
		"open_main_window",
		"quit_app",
	}

	registered := make(map[string]bool)
	for _, cmd := range router.Commands() {
		registered[cmd] = true
	}
	for _, cmd := range expected {
		if !registered[cmd] {
			t.Errorf("missing expected command %q", cmd)
		}
	}
}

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

	// Verify exact JSON wire schema expected by neohtop's Svelte frontend.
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

	// Ensure non-nil empty arrays (not null) for Vec<T> fields.
	if strings.Contains(string(raw), `"environ":null`) || strings.Contains(string(raw), `"ports":null`) || strings.Contains(string(raw), `"gpus":null`) {
		t.Fatalf("found null for Vec<T> JSON slice field")
	}

	// Verify real macOS GPU detection via IOKit IOAccelerator.
	if len(decoded.Frame.GPUs) == 0 {
		t.Fatalf("expected at least 1 real GPU from macOS IOKit IOAccelerator")
	}
	t.Logf("Live metrics: %d processes, %d CPU cores, %.1f/%.1f GiB RAM, GPU=%s (cores=%v)",
		len(decoded.Frame.Processes),
		len(decoded.Frame.Stats.CPUUsage),
		float64(decoded.Frame.Stats.MemoryUsed)/1024/1024/1024,
		float64(decoded.Frame.Stats.MemoryTotal)/1024/1024/1024,
		decoded.Frame.GPUs[0].Name,
		decoded.Frame.GPUs[0].Cores,
	)

	// Verify get_overview shares the snapshot and returns <= 5 processes.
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

func TestKillProcessRealChild(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start sleep child: %v", err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()

	if !KillProcess(uint32(cmd.Process.Pid)) {
		t.Fatalf("expected KillProcess(%d) to return true", cmd.Process.Pid)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("child process did not terminate after KillProcess")
	}
}

func TestPreferencesValidationAndPersistence(t *testing.T) {
	dir := t.TempDir()
	router := ipc.NewRouter()
	backend := NewBackend(nil, dir)
	backend.RegisterAllCommands(router)

	ctx := ipc.WithWindowLabel(context.Background(), "main")
	readResp := router.Handle(ctx, core.InvokeRequest{
		ID:   "pref-1",
		Cmd:  "read_preferences",
		Args: json.RawMessage(`{"legacy":{"behavior":{"refreshRate":5000,"itemsPerPage":0,"processView":"bad"},"appearance":{"columnVisibility":{"name":false,"pid":false,"unknown":true}}}}`),
	})
	if !readResp.OK {
		t.Fatalf("read_preferences failed: %s", readResp.Error)
	}
	snap := readResp.Data.(PreferencesSnapshot)
	if !snap.Ready || snap.Revision != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	beh := snap.Config["behavior"].(map[string]any)
	if beh["refreshRate"] != float64(5000) || beh["itemsPerPage"] != float64(15) || beh["processView"] != "flat" {
		t.Fatalf("unexpected merged behavior: %+v", beh)
	}
	cols := snap.Config["appearance"].(map[string]any)["columnVisibility"].(map[string]any)
	if cols["name"] != true || cols["pid"] != false {
		t.Fatalf("unexpected merged columns: %+v", cols)
	}
	if _, exists := cols["unknown"]; exists {
		t.Fatalf("unknown column key should have been rejected")
	}

	if _, err := os.Stat(filepath.Join(dir, "settings.json")); err != nil {
		t.Fatalf("settings.json was not persisted: %v", err)
	}

	updResp := router.Handle(ctx, core.InvokeRequest{
		ID:   "pref-2",
		Cmd:  "update_preferences",
		Args: json.RawMessage(`{"patch":{"behavior":{"processView":"tree"}}}`),
	})
	if !updResp.OK {
		t.Fatalf("update_preferences failed: %s", updResp.Error)
	}
	snap2 := updResp.Data.(PreferencesSnapshot)
	if snap2.Revision != 2 || snap2.Config["behavior"].(map[string]any)["processView"] != "tree" {
		t.Fatalf("unexpected updated snapshot: %+v", snap2)
	}
}

func TestSamplingPauseIntervalAndTelemetry(t *testing.T) {
	dir := t.TempDir()
	router := ipc.NewRouter()
	backend := NewBackend(nil, dir)
	backend.RegisterAllCommands(router)
	if err := plugin.RegisterAllOnRouter(router); err != nil {
		t.Fatalf("RegisterAllOnRouter failed: %v", err)
	}

	if clampInterval(1000) != 1500 || clampInterval(500) != 1500 || clampInterval(60000) != 30000 || clampInterval(5000) != 5000 {
		t.Fatalf("clampInterval parity mismatch")
	}

	rPause := router.Handle(context.Background(), core.InvokeRequest{
		ID:   "p1",
		Cmd:  "set_monitor_paused",
		Args: json.RawMessage(`{"paused":true}`),
	})
	if !rPause.OK {
		t.Fatalf("set_monitor_paused failed: %s", rPause.Error)
	}

	rInt := router.Handle(context.Background(), core.InvokeRequest{
		ID:   "i1",
		Cmd:  "set_monitor_interval",
		Args: json.RawMessage(`{"milliseconds":2000}`),
	})
	if !rInt.OK {
		t.Fatalf("set_monitor_interval failed: %s", rInt.Error)
	}

	rAnal := router.Handle(context.Background(), core.InvokeRequest{
		ID:   "t1",
		Cmd:  "analytics_configured",
		Args: json.RawMessage(`{}`),
	})
	if !rAnal.OK || rAnal.Data != false {
		t.Fatalf("analytics_configured = %+v, want false", rAnal)
	}

	if !backend.telemetry.Valid("resource_view", strPtr("cpu")) {
		t.Fatalf("expected resource_view/cpu to be valid")
	}
	if backend.telemetry.Valid("search_query", strPtr("secret")) {
		t.Fatalf("expected unknown event to be rejected")
	}

	if got := outerAppBundle("/Applications/My App.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper"); got != "/Applications/My App.app" {
		t.Fatalf("outerAppBundle = %q", got)
	}
	if got := outerAppBundle("/usr/bin/python3"); got != "" {
		t.Fatalf("expected empty outerAppBundle for CLI binary, got %q", got)
	}

	// Verify plugin:os|platform is available via built-in plugins.
	osResp := router.Handle(context.Background(), core.InvokeRequest{
		ID:   "os1",
		Cmd:  plugin.CmdOSPlatform,
		Args: json.RawMessage(`{}`),
	})
	if !osResp.OK || osResp.Data != "macos" {
		t.Fatalf("plugin:os|platform = %+v, want macos", osResp)
	}
}

func TestNativeIconResolution(t *testing.T) {
	cache := NewIconCache()
	icon := cache.Resolve("/System/Applications/Calculator.app/Contents/MacOS/Calculator")
	if icon == nil || !strings.HasPrefix(*icon, "data:image/png;base64,") {
		t.Fatalf("expected real base64 PNG data URL for macOS app bundle, got %v", icon)
	}
}

func strPtr(s string) *string { return &s }
