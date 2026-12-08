//go:build darwin

package main

import (
	"context"
	"embed"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/protocol"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

//go:embed gouri.conf.json
var embeddedConfigJSON []byte

//go:embed all:dist
var embeddedDistFS embed.FS

type Backend struct {
	hub         *SamplingHub
	sysMon      *SystemMonitor
	procMon     *ProcessMonitor
	gpuMon      *GPUMonitor
	icons       *IconCache
	prefs       *PreferencesService
	telemetry   *TelemetryService
	companion   *CompanionManager
	desktop     *DesktopController
	app         *darwin.App
	emitGlobal  func(event string, payload any)
	quitHandler func()
}

func resolveConfigDir(identifier string) string {
	if custom := strings.TrimSpace(os.Getenv("NEOHTOP_CONFIG_DIR")); custom != "" {
		return custom
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, identifier)
}

func NewBackend(app *darwin.App, configDir string) *Backend {
	sysMon := NewSystemMonitor()
	procMon := NewProcessMonitor()
	gpuMon := NewGPUMonitor()
	hub := NewSamplingHub(sysMon, procMon, gpuMon)
	icons := NewIconCache()
	icons.useMainQueue = app != nil
	telemetry := NewTelemetryService(configDir)
	companion := NewCompanionManager(app, hub, telemetry)
	desktop := NewDesktopController(app, companion, telemetry)

	emitFn := func(event string, payload any) {
		if app != nil {
			_ = app.Emit(event, payload)
		}
	}
	prefs := NewPreferencesService(configDir, telemetry, func(snap PreferencesSnapshot) {
		emitFn("preferences-change", snap)
	})

	return &Backend{
		hub:        hub,
		sysMon:     sysMon,
		procMon:    procMon,
		gpuMon:     gpuMon,
		icons:      icons,
		prefs:      prefs,
		telemetry:  telemetry,
		companion:  companion,
		desktop:    desktop,
		app:        app,
		emitGlobal: emitFn,
		quitHandler: func() {
			if app != nil {
				app.Quit()
			}
		},
	}
}

func unmarshalArgs(raw json.RawMessage, dst any) error {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

// RegisterAllCommands binds all 18 Abdenasser/neohtop Tauri commands onto r (100% parity, 0 stubs).
func (b *Backend) RegisterAllCommands(r *ipc.Router) {
	// 1. get_processes
	r.Bind("get_processes", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			IncludeGPUCamel   *bool `json:"includeGpu"`
			IncludeGPUSnake   *bool `json:"include_gpu"`
			IncludePortsCamel *bool `json:"includePorts"`
			IncludePortsSnake *bool `json:"include_ports"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		includeGPU := false
		if args.IncludeGPUCamel != nil {
			includeGPU = *args.IncludeGPUCamel
		} else if args.IncludeGPUSnake != nil {
			includeGPU = *args.IncludeGPUSnake
		}
		includePorts := false
		if args.IncludePortsCamel != nil {
			includePorts = *args.IncludePortsCamel
		} else if args.IncludePortsSnake != nil {
			includePorts = *args.IncludePortsSnake
		}

		b.hub.SetProcessGPU(includeGPU)
		snap, err := b.hub.Read()
		if err != nil {
			return nil, err
		}

		if includePorts {
			if snap.Paused {
				msg := "Resume updates to search local ports."
				snap.PortError = &msg
			} else {
				ports, pErr := collectPortsByPID()
				if pErr != nil {
					msg := pErr.Error()
					snap.PortError = &msg
				} else {
					frameCopy := *snap.Frame
					procsCopy := make([]ProcessInfo, len(snap.Frame.Processes))
					copy(procsCopy, snap.Frame.Processes)
					for i := range procsCopy {
						if ps, ok := ports[procsCopy[i].PID]; ok && len(ps) > 0 {
							procsCopy[i].Ports = ps
						} else {
							procsCopy[i].Ports = []uint16{}
						}
					}
					frameCopy.Processes = procsCopy
					snap.Frame = &frameCopy
				}
			}
		}
		return snap, nil
	})

	// 2. kill_process
	r.Bind("kill_process", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			PID uint32 `json:"pid"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		return KillProcess(args.PID), nil
	})

	// 3. get_process_icons
	r.Bind("get_process_icons", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Requests []IconRequest `json:"requests"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		if len(args.Requests) > maxIconBatch {
			return nil, errors.New("Too many icon requests")
		}
		replies := make([]IconReply, 0, len(args.Requests))
		for _, req := range args.Requests {
			exePath := b.procMon.ProcessExePath(req.PID, req.StartTime)
			var icon *string
			if exePath != "" {
				icon = b.icons.Resolve(exePath)
			}
			replies = append(replies, IconReply{
				PID:       req.PID,
				StartTime: req.StartTime,
				Icon:      icon,
			})
		}
		return replies, nil
	})

	// 4. get_overview
	r.Bind("get_overview", func(_ context.Context, _ json.RawMessage) (any, error) {
		snap, err := b.hub.Read()
		if err != nil {
			return nil, err
		}
		return snap.ToOverview(), nil
	})

	// 5. set_monitor_paused
	r.Bind("set_monitor_paused", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Paused bool `json:"paused"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		b.hub.Pause(args.Paused)
		b.emitGlobal("monitor-control", nil)
		return nil, nil
	})

	// 6. set_monitor_interval
	r.Bind("set_monitor_interval", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Milliseconds uint64 `json:"milliseconds"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		b.hub.SetInterval(args.Milliseconds)
		return nil, nil
	})

	// 7. read_preferences
	r.Bind("read_preferences", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Legacy map[string]any `json:"legacy"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		label := ipc.WindowLabelFromContext(ctx)
		if label == "" {
			label = "main"
		}
		return b.prefs.Read(label, args.Legacy)
	})

	// 8. update_preferences
	r.Bind("update_preferences", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Patch map[string]any `json:"patch"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		return b.prefs.Update(args.Patch)
	})

	// 9. track_usage
	r.Bind("track_usage", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Event string  `json:"event"`
			Value *string `json:"value"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		b.telemetry.Track(args.Event, args.Value)
		return nil, nil
	})

	// 10. analytics_configured
	r.Bind("analytics_configured", func(_ context.Context, _ json.RawMessage) (any, error) {
		return b.telemetry.Configured(), nil
	})

	// 11. open_settings
	r.Bind("open_settings", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Pane *string `json:"pane"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		return nil, b.desktop.OpenSettings(args.Pane)
	})

	// 12. settings_pane
	r.Bind("settings_pane", func(_ context.Context, _ json.RawMessage) (any, error) {
		return b.desktop.SettingsPane(), nil
	})

	// 13. open_about
	r.Bind("open_about", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Check bool `json:"check"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		return nil, b.desktop.OpenAbout(args.Check)
	})

	// 14. configure_companion
	r.Bind("configure_companion", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Enabled          bool  `json:"enabled"`
			KeepRunningCamel *bool `json:"keepRunning"`
			KeepRunningSnake *bool `json:"keep_running"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		keepRunning := false
		if args.KeepRunningCamel != nil {
			keepRunning = *args.KeepRunningCamel
		} else if args.KeepRunningSnake != nil {
			keepRunning = *args.KeepRunningSnake
		}
		return nil, b.companion.Configure(args.Enabled, keepRunning)
	})

	// 15. show_companion
	r.Bind("show_companion", func(_ context.Context, _ json.RawMessage) (any, error) {
		return nil, b.companion.Show()
	})

	// 16. hide_companion
	r.Bind("hide_companion", func(_ context.Context, _ json.RawMessage) (any, error) {
		b.companion.Hide()
		return nil, nil
	})

	// 17. open_main_window
	r.Bind("open_main_window", func(_ context.Context, raw json.RawMessage) (any, error) {
		var args struct {
			Process *ProcessTarget `json:"process"`
		}
		if err := unmarshalArgs(raw, &args); err != nil {
			return nil, err
		}
		return nil, b.companion.OpenMainWithProcess(args.Process)
	})

	// 18. quit_app
	r.Bind("quit_app", func(_ context.Context, _ json.RawMessage) (any, error) {
		if b.quitHandler != nil {
			go b.quitHandler()
		}
		return nil, nil
	})
}

func resolveFrontendFS(cfg core.Config) (fs.FS, error) {
	if sub, err := fs.Sub(embeddedDistFS, "dist"); err == nil {
		if f, err := sub.Open("index.html"); err == nil {
			_ = f.Close()
			return sub, nil
		}
	}
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "..", "Resources", "dist"),
			filepath.Join(exeDir, "dist"),
		)
	}
	if cfg.Build.FrontendDist != "" {
		candidates = append(candidates, cfg.Build.FrontendDist)
	}
	candidates = append(candidates, "../build", "./dist")

	for _, dir := range candidates {
		indexPath := filepath.Join(dir, "index.html")
		if st, err := os.Stat(indexPath); err == nil && !st.IsDir() {
			return os.DirFS(dir), nil
		}
	}
	return nil, fmt.Errorf("frontend dist not found (checked %v)", candidates)
}

func init() {
	runtime.LockOSThread()
}

func main() {
	smokeTest := flag.Bool("smoke-test", false, "run headless smoke verification and exit")
	e2eProbe := flag.Bool("e2e-probe", false, "run live WKWebView DOM/metrics probe and print JSON report")
	initialFilter := flag.String("filter", "", "optional initial process search filter for automated UI verification")
	flag.Parse()

	cfg, err := core.ParseConfig(embeddedConfigJSON)
	if err != nil {
		fmt.Fprintf(os.Stderr, "parse config: %v\n", err)
		os.Exit(1)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	router := ipc.NewRouter()

	var backend *Backend
	opts := []darwin.Option{
		darwin.WithLogger(logger),
		darwin.WithRouter(func(ctx context.Context, raw []byte) (string, error) {
			resp := router.HandleRaw(ctx, raw)
			return ipc.FormatResolveJS(resp)
		}),
		darwin.WithInitScript(ipc.BridgeScript()),
		darwin.WithInitScript(plugin.OSInitScript()),
		darwin.WithMenu(buildNeoHtopMenu()),
		darwin.WithMenuHandler(func(id string) {
			if backend != nil && backend.desktop != nil {
				backend.desktop.HandleMenuEvent(id)
			}
		}),
	}

	if *smokeTest {
		opts = append(opts, darwin.WithSmokeTest(12*time.Second))
	}

	// Optional E2E probe script injected before navigation when --e2e-probe or --smoke-test is passed.
	if *smokeTest || *e2eProbe {
		opts = append(opts, darwin.WithInitScript(`
(() => {
  const s = (window.__GOURI_CUJ_PROBE__ = window.__GOURI_CUJ_PROBE__ || { jsErrors: [], consoleErrors: [], consoleWarnings: [] });
  if (!s.installed) {
    s.installed = true;
    window.addEventListener('error', (e) => s.jsErrors.push(e.message || String(e.error || 'error')));
    window.addEventListener('unhandledrejection', (e) => s.jsErrors.push(String(e.reason || 'unhandledrejection')));
    const ce = console.error.bind(console);
    console.error = (...a) => { s.consoleErrors.push(a.map(String).join(' ')); ce(...a); };
    const cw = console.warn.bind(console);
    console.warn = (...a) => { s.consoleWarnings.push(a.map(String).join(' ')); cw(...a); };
  }
})();
`))
	}

	app, err := darwin.NewApp(opts...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "init darwin app: %v\n", err)
		os.Exit(1)
	}

	devMode := false
	if devURL := strings.TrimSpace(os.Getenv("GOURI_DEV_URL")); devURL != "" {
		cfg.Build.DevURL = devURL
		devMode = true
	}

	distFS, err := resolveFrontendFS(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "resolve frontend: %v\n", err)
		os.Exit(1)
	}
	cfg.Assets = distFS

	if err := app.Configure(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "configure app: %v\n", err)
		os.Exit(1)
	}

	protoRouter, err := protocol.NewFromConfig(cfg, devMode, ipc.NewBinaryRegistry())
	if err != nil {
		fmt.Fprintf(os.Stderr, "protocol router: %v\n", err)
		os.Exit(1)
	}
	if err := protocol.AttachDarwin(app, protoRouter); err != nil {
		fmt.Fprintf(os.Stderr, "attach darwin protocol: %v\n", err)
		os.Exit(1)
	}

	if err := plugin.RegisterAllOnRouter(
		router,
		plugin.WithAppConfig(cfg),
		plugin.WithWindowController(app),
	); err != nil {
		fmt.Fprintf(os.Stderr, "register plugins: %v\n", err)
		os.Exit(1)
	}

	configDir := resolveConfigDir(cfg.Identifier)
	backend = NewBackend(app, configDir)
	backend.RegisterAllCommands(router)

	// Match src-tauri/src/companion.rs window_event close interception.
	app.SetOnWindowCloseRequested(func(label string) bool {
		switch label {
		case "overview":
			backend.companion.Hide()
			return false
		case "settings", "about":
			_ = app.HideWindow(label)
			return false
		case "main":
			if backend.companion.KeepRunning() {
				_ = app.HideWindow("main")
				return false
			}
			app.Quit()
			return true
		default:
			return true
		}
	})

	// Match src-tauri/src/main.rs RunEvent::Reopen.
	app.SetOnReopen(func(hasVisibleWindows bool) bool {
		auxVisible := app.WindowIsVisible("settings") || app.WindowIsVisible("about")
		if !hasVisibleWindows || !auxVisible {
			_ = backend.companion.OpenMain()
		}
		return true
	})

	if q := strings.TrimSpace(*initialFilter); q != "" {
		qJSON, _ := json.Marshal(q)
		go func() {
			time.Sleep(2500 * time.Millisecond)
			if w, ok := app.WindowByLabel("main"); ok {
				_ = w.Eval(`(function(){
  const input = document.querySelector('input[aria-label="Search processes"]');
  if (input) {
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
    setter.call(input, ` + string(qJSON) + `);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  }
})();`)
			}
		}()
	}

	if *smokeTest || *e2eProbe {
		router.Bind("__e2e_report", func(_ context.Context, raw json.RawMessage) (any, error) {
			fmt.Fprintf(os.Stdout, "E2E_REPORT=%s\n", string(raw))
			if q := strings.TrimSpace(*initialFilter); q != "" {
		qJSON, _ := json.Marshal(q)
		go func() {
			time.Sleep(2500 * time.Millisecond)
			if w, ok := app.WindowByLabel("main"); ok {
				_ = w.Eval(`(function(){
  const input = document.querySelector('input[aria-label="Search processes"]');
  if (input) {
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
    setter.call(input, ` + string(qJSON) + `);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  }
})();`)
			}
		}()
	}

	if *smokeTest || *e2eProbe {
				go func() {
					time.Sleep(150 * time.Millisecond)
					app.Quit()
				}()
			}
			return true, nil
		})
		go func() {
			deadline := time.Now().Add(8 * time.Second)
			evalReport := func(force bool) {
				if w, ok := app.WindowByLabel("main"); ok {
					forceStr := "false"
					if force {
						forceStr = "true"
					}
					_ = w.Eval(`(function(){
  const rows = document.querySelectorAll('tbody tr, [data-slot="table-row"], tr').length;
  const text = (document.body && document.body.innerText) || '';
  const hasCPU = /CPU/i.test(text) && /%/.test(text);
  const hasMem = /Memory|RAM|GB|MiB|MB/i.test(text);
  const imgs = [...document.querySelectorAll('img')];
  const brokenImages = imgs.filter(i => {
    const st = getComputedStyle(i);
    return st.display !== 'none' && st.visibility !== 'hidden' && i.getClientRects().length > 0 && !(i.complete && i.naturalWidth > 0);
  }).length;
  const s = window.__GOURI_CUJ_PROBE__ || { jsErrors: [], consoleErrors: [], consoleWarnings: [] };
  if (` + forceStr + ` || (rows >= 5 && hasCPU && hasMem)) {
    window.__GOURI__.invoke('__e2e_report', {
      forced: ` + forceStr + `,
      url: location.href,
      title: document.title,
      rows: rows,
      hasCPU: hasCPU,
      hasMem: hasMem,
      imgCount: imgs.length,
      brokenImages: brokenImages,
      uncaughtJsErrors: s.jsErrors.length,
      consoleErrors: s.consoleErrors.length,
      jsErrors: s.jsErrors,
      consoleErrorMsgs: s.consoleErrors,
      sampleText: text.slice(0, 600)
    });
  }
})();`)
				}
			}
			for time.Now().Before(deadline) {
				time.Sleep(1500 * time.Millisecond)
				evalReport(false)
			}
			evalReport(true)
			time.Sleep(1500 * time.Millisecond)
			app.Quit()
		}()
	}

	if err := app.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "run app: %v\n", err)
		os.Exit(1)
	}
}
