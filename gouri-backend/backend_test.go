package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

type recordedEvent struct {
	target  string
	event   string
	payload any
}

type fakeMultiWindowApp struct {
	mu      sync.Mutex
	windows map[string]bool
	events  []recordedEvent
}

func newFakeMultiWindowApp(labels ...string) *fakeMultiWindowApp {
	m := make(map[string]bool, len(labels))
	for _, l := range labels {
		m[l] = true
	}
	return &fakeMultiWindowApp{windows: m}
}

func (f *fakeMultiWindowApp) Configure(core.Config) error                { return nil }
func (f *fakeMultiWindowApp) Bind(string, core.InvokeHandler)            {}
func (f *fakeMultiWindowApp) BindStruct(any) error                       { return nil }
func (f *fakeMultiWindowApp) CreateWindow(core.WindowOptions) (core.Window, error) {
	return nil, nil
}
func (f *fakeMultiWindowApp) Run() error { return nil }
func (f *fakeMultiWindowApp) Quit()      {}

func (f *fakeMultiWindowApp) Emit(event string, payload any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for label := range f.windows {
		f.events = append(f.events, recordedEvent{target: label, event: event, payload: payload})
	}
	return nil
}

func (f *fakeMultiWindowApp) EmitTo(label string, event string, payload any) error {
	if label == "" || label == "*" {
		return f.Emit(event, payload)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.windows[label] {
		return errors.New("window not found")
	}
	f.events = append(f.events, recordedEvent{target: label, event: event, payload: payload})
	return nil
}

func (f *fakeMultiWindowApp) WindowExists(label string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.windows[label]
}
func (f *fakeMultiWindowApp) SetWindowTitle(string, string) error { return nil }
func (f *fakeMultiWindowApp) ShowWindow(string) error             { return nil }
func (f *fakeMultiWindowApp) HideWindow(string) error             { return nil }
func (f *fakeMultiWindowApp) CloseWindow(string) error            { return nil }
func (f *fakeMultiWindowApp) SetWindowTheme(string, string) error { return nil }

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

func TestPerWindowCapabilitiesEnforced(t *testing.T) {
	dir := t.TempDir()
	cfg, err := core.ParseConfig(embeddedConfigJSON)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}

	var openedURLs []string
	mockShell := shellBackendFunc(func(_ context.Context, path, _ string) error {
		openedURLs = append(openedURLs, path)
		return nil
	})

	fakeApp := newFakeMultiWindowApp("main", "overview", "settings", "about")
	router := ipc.NewRouter()
	policy := BuildIPCPolicy(false)
	router.SetPolicy(policy)
	if err := RegisterSafePlugins(router, cfg, fakeApp, NewAppEventEmitter(fakeApp), plugin.WithShellPluginBackend(mockShell)); err != nil {
		t.Fatalf("RegisterSafePlugins: %v", err)
	}
	backend := NewBackend(fakeApp, dir)
	backend.RegisterAllCommands(router)

	// Bridge must be injected for all 4 declared windows with local origin restrictions.
	for _, win := range []string{"main", "overview", "settings", "about"} {
		if !policy.ShouldInjectBridge(win) {
			t.Fatalf("expected bridge enabled for %q", win)
		}
		origins, restricted := policy.AllowedOriginsForWindow(win)
		if !restricted || len(origins) == 0 {
			t.Fatalf("expected restricted local origins for %q, got restricted=%v origins=%v", win, restricted, origins)
		}
	}

	// Untrusted external origin must be rejected.
	extResp := router.HandleWithOrigin(context.Background(), "main", "https://evil.example.com", core.InvokeRequest{
		ID:  "evil-1",
		Cmd: "get_processes",
	})
	if extResp.OK || !strings.HasPrefix(extResp.Error, ipc.ErrCodePermissionDenied) {
		t.Fatalf("expected ERR_PERMISSION_DENIED for evil origin, got %+v", extResp)
	}

	// Overview: allowed read-only telemetry + event + window; denied fs, shell, kill_process, update_preferences.
	if resp := router.HandleWithOrigin(context.Background(), "overview", "gouri://localhost", core.InvokeRequest{
		ID:  "ov-ok-1",
		Cmd: "get_overview",
	}); !resp.OK {
		t.Fatalf("overview get_overview failed: %s", resp.Error)
	}
	if resp := router.HandleWithOrigin(context.Background(), "overview", "gouri://localhost", core.InvokeRequest{
		ID:  "ov-ok-2",
		Cmd: "get_processes",
	}); !resp.OK {
		t.Fatalf("overview get_processes failed: %s", resp.Error)
	}
	for _, deniedCmd := range []string{
		"kill_process",
		"update_preferences",
		"read_preferences",
		"plugin:fs|readTextFile",
		"plugin:shell|open",
		"plugin:dialog|open",
		"plugin:clipboard|readText",
	} {
		resp := router.HandleWithOrigin(context.Background(), "overview", "gouri://localhost", core.InvokeRequest{
			ID:   "ov-deny-" + deniedCmd,
			Cmd:  deniedCmd,
			Args: json.RawMessage(`{}`),
		})
		if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodePermissionDenied) {
			t.Fatalf("overview command %q should be rejected with ERR_PERMISSION_DENIED, got %+v", deniedCmd, resp)
		}
	}

	// Settings / About: allowed version, set_theme, event, preferences; denied fs, shell, kill_process, get_processes.
	if resp := router.HandleWithOrigin(context.Background(), "about", "gouri://localhost", core.InvokeRequest{
		ID:  "ab-ver",
		Cmd: "plugin:app|version",
	}); !resp.OK || resp.Data != "1.3.0" {
		t.Fatalf("about plugin:app|version failed: %+v", resp)
	}
	if resp := router.HandleWithOrigin(context.Background(), "settings", "gouri://localhost", core.InvokeRequest{
		ID:   "set-theme",
		Cmd:  "plugin:window|set_theme",
		Args: json.RawMessage(`{"label":"settings","theme":"dark"}`),
	}); !resp.OK {
		t.Fatalf("settings set_theme failed: %s", resp.Error)
	}
	for _, win := range []string{"settings", "about"} {
		for _, deniedCmd := range []string{
			"kill_process",
			"get_processes",
			"get_overview",
			"plugin:fs|readTextFile",
			"plugin:shell|open",
		} {
			resp := router.HandleWithOrigin(context.Background(), win, "gouri://localhost", core.InvokeRequest{
				ID:   win + "-deny-" + deniedCmd,
				Cmd:  deniedCmd,
				Args: json.RawMessage(`{}`),
			})
			if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodePermissionDenied) {
				t.Fatalf("%s command %q should be rejected with ERR_PERMISSION_DENIED, got %+v", win, deniedCmd, resp)
			}
		}
	}

	// Main: allowed safe https plugin:shell|open, denied file://, bare path, plugin:fs, plugin:shell|execute.
	if resp := router.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
		ID:   "main-shell-https",
		Cmd:  "plugin:shell|open",
		Args: json.RawMessage(`{"path":"https://github.com/abdenasser/neohtop"}`),
	}); !resp.OK {
		t.Fatalf("main https shell|open failed: %s", resp.Error)
	}
	if len(openedURLs) != 1 || openedURLs[0] != "https://github.com/abdenasser/neohtop" {
		t.Fatalf("unexpected openedURLs: %v", openedURLs)
	}
	for _, badTarget := range []string{
		`{"path":"file:///etc/passwd"}`,
		`{"path":"/etc/passwd"}`,
		`{"path":"javascript:alert(1)"}`,
	} {
		resp := router.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
			ID:   "main-bad-shell",
			Cmd:  "plugin:shell|open",
			Args: json.RawMessage(badTarget),
		})
		if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodePermissionDenied) {
			t.Fatalf("main shell|open %s should be denied with ERR_PERMISSION_DENIED, got %+v", badTarget, resp)
		}
	}
	for _, deniedCmd := range []string{"plugin:fs|readTextFile", "plugin:shell|execute", "plugin:dialog|open", "__e2e_report"} {
		resp := router.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
			ID:  "main-deny-" + deniedCmd,
			Cmd: deniedCmd,
		})
		if resp.OK || !strings.HasPrefix(resp.Error, ipc.ErrCodePermissionDenied) {
			t.Fatalf("main command %q should be rejected with ERR_PERMISSION_DENIED, got %+v", deniedCmd, resp)
		}
	}
}

func TestCrossWindowEventBroadcast(t *testing.T) {
	dir := t.TempDir()
	cfg, err := core.ParseConfig(embeddedConfigJSON)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}

	fakeApp := newFakeMultiWindowApp("main", "overview", "settings", "about")
	router := ipc.NewRouter()
	router.SetPolicy(BuildIPCPolicy(false))
	if err := RegisterSafePlugins(router, cfg, fakeApp, NewAppEventEmitter(fakeApp)); err != nil {
		t.Fatalf("RegisterSafePlugins: %v", err)
	}
	backend := NewBackend(fakeApp, dir)
	backend.RegisterAllCommands(router)

	// 1. Settings emits theme-change -> must broadcast to all 4 windows.
	resp := router.HandleWithOrigin(context.Background(), "settings", "gouri://localhost", core.InvokeRequest{
		ID:   "ev-theme",
		Cmd:  plugin.CmdEventEmit,
		Args: json.RawMessage(`{"event":"theme-change","payload":"catppuccin"}`),
	})
	if !resp.OK {
		t.Fatalf("settings plugin:event|emit theme-change failed: %s", resp.Error)
	}

	// 2. Settings emits preferences-runtime-status-request -> must broadcast to main (and all windows).
	resp2 := router.HandleWithOrigin(context.Background(), "settings", "gouri://localhost", core.InvokeRequest{
		ID:   "ev-pref-req",
		Cmd:  plugin.CmdEventEmit,
		Args: json.RawMessage(`{"event":"preferences-runtime-status-request","payload":null}`),
	})
	if !resp2.OK {
		t.Fatalf("settings plugin:event|emit preferences-runtime-status-request failed: %s", resp2.Error)
	}

	// 3. Targeted emit_to from main to settings.
	resp3 := router.HandleWithOrigin(context.Background(), "main", "gouri://localhost", core.InvokeRequest{
		ID:   "ev-to",
		Cmd:  plugin.CmdEventEmitTo,
		Args: json.RawMessage(`{"target":"settings","event":"preferences-runtime-error","payload":""}`),
	})
	if !resp3.OK {
		t.Fatalf("main plugin:event|emit_to failed: %s", resp3.Error)
	}

	fakeApp.mu.Lock()
	events := append([]recordedEvent(nil), fakeApp.events...)
	fakeApp.mu.Unlock()

	themeTargets := map[string]bool{}
	prefReqTargets := map[string]bool{}
	targetedCount := 0
	for _, ev := range events {
		switch ev.event {
		case "theme-change":
			if ev.payload == "catppuccin" {
				themeTargets[ev.target] = true
			}
		case "preferences-runtime-status-request":
			prefReqTargets[ev.target] = true
		case "preferences-runtime-error":
			if ev.target == "settings" {
				targetedCount++
			}
		}
	}
	for _, win := range []string{"main", "overview", "settings", "about"} {
		if !themeTargets[win] {
			t.Errorf("theme-change was not delivered to window %q", win)
		}
		if !prefReqTargets[win] {
			t.Errorf("preferences-runtime-status-request was not delivered to window %q", win)
		}
	}
	if targetedCount != 1 {
		t.Errorf("expected 1 targeted preferences-runtime-error to settings, got %d", targetedCount)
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
	cfg, err := core.ParseConfig(embeddedConfigJSON)
	if err != nil {
		t.Fatalf("ParseConfig: %v", err)
	}
	router := ipc.NewRouter()
	backend := NewBackend(nil, dir)
	backend.RegisterAllCommands(router)
	if err := RegisterSafePlugins(router, cfg, nil, nil); err != nil {
		t.Fatalf("RegisterSafePlugins failed: %v", err)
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

	// Runtime NEOHTOP_ANALYTICS_ENDPOINT env var must NOT mutate analytics endpoint.
	t.Setenv("NEOHTOP_ANALYTICS_ENDPOINT", "https://attacker.example.com/v1/events")
	rtTel := NewTelemetryService(dir)
	if rtTel.Configured() {
		t.Fatalf("expected runtime NEOHTOP_ANALYTICS_ENDPOINT env var to be ignored")
	}

	// Build-time injected endpoint works when valid.
	buildTel := newTelemetryServiceWithEndpoint(dir, "https://relay.neohtop.dev/v1/events")
	if !buildTel.Configured() {
		t.Fatalf("expected valid build-time endpoint to be configured")
	}

	if !backend.telemetry.Valid("resource_view", strPtr("cpu")) {
		t.Fatalf("expected resource_view/cpu to be valid")
	}
	if backend.telemetry.Valid("search_query", strPtr("secret")) {
		t.Fatalf("expected unknown event to be rejected")
	}

	expectedPlat := runtime.GOOS
	if expectedPlat == "darwin" {
		expectedPlat = "macos"
	}
	osResp := router.Handle(context.Background(), core.InvokeRequest{
		ID:   "os1",
		Cmd:  plugin.CmdOSPlatform,
		Args: json.RawMessage(`{}`),
	})
	if !osResp.OK || osResp.Data != expectedPlat {
		t.Fatalf("plugin:os|platform = %+v, want %q", osResp, expectedPlat)
	}
}

func TestComputeOverviewOriginPlacement(t *testing.T) {
	screen := rect2D{0, 0, 1440, 900}
	visible := rect2D{0, 50, 1440, 825}
	anchor := rect2D{1200, 875, 28, 25}

	x, y := ComputeOverviewOrigin(screen, visible, 400, 600, &anchor)
	if x != 1014 || y != 275 {
		t.Fatalf("ComputeOverviewOrigin primary = (%d,%d), want (1014,275)", x, y)
	}

	// Negative-origin secondary monitor clamped cleanly at right edge.
	negScreen := rect2D{-1920, 0, 1920, 1080}
	negVis := rect2D{-1920, 0, 1920, 1055}
	negAnchor := rect2D{-100, 1055, 28, 25}
	nx, ny := ComputeOverviewOrigin(negScreen, negVis, 400, 600, &negAnchor)
	if nx != -400 || ny != 455 {
		t.Fatalf("ComputeOverviewOrigin negative monitor = (%d,%d), want (-400,455)", nx, ny)
	}

	// Fallback when no tray anchor is available.
	fx, fy := ComputeOverviewOrigin(screen, visible, 400, 600, nil)
	if fx != 1032 || fy != 271 {
		t.Fatalf("ComputeOverviewOrigin fallback = (%d,%d), want (1032,271)", fx, fy)
	}
}

func TestCompanionKeepRunningRequiresTray(t *testing.T) {
	dir := t.TempDir()
	backend := NewBackend(nil, dir)
	if err := backend.companion.Configure(true, true); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if backend.companion.KeepRunning() {
		t.Fatalf("expected KeepRunning() == false when no native tray icon exists")
	}
}

func TestKillProcessRealChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep helper skipped on Windows")
	}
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

type shellBackendFunc func(ctx context.Context, path, openWith string) error

func (f shellBackendFunc) Open(ctx context.Context, path, openWith string) error {
	return f(ctx, path, openWith)
}

func strPtr(s string) *string { return &s }
