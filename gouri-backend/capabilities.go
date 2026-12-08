package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/ipc"
	"github.com/choism4/gouri/pkg/plugin"
)

// BuildIPCPolicy builds a fail-closed per-window IPCPolicy matching upstream
// src-tauri/capabilities/{default,overview,settings}.json.
func BuildIPCPolicy(allowE2EReport bool) *ipc.IPCPolicy {
	localOrigins := []string{
		"gouri://localhost",
		"http://localhost:*",
		"https://localhost:*",
		"http://127.0.0.1:*",
	}

	mainAllowed := []string{
		"plugin:event|*",
		"plugin:app|version",
		"plugin:app|name",
		"plugin:window|*",
		"plugin:path|*",
		"plugin:webview|*",
		"plugin:menu|*",
		"plugin:os|*",
		"plugin:shell|open",
		"get_processes",
		"kill_process",
		"get_process_icons",
		"get_overview",
		"set_monitor_paused",
		"set_monitor_interval",
		"read_preferences",
		"update_preferences",
		"track_usage",
		"analytics_configured",
		"open_settings",
		"settings_pane",
		"open_about",
		"configure_companion",
		"show_companion",
		"hide_companion",
		"open_main_window",
		"quit_app",
	}
	if allowE2EReport {
		mainAllowed = append(mainAllowed, "__e2e_report")
	}

	return &ipc.IPCPolicy{
		DefaultDeny: true,
		Rules: []ipc.CapabilityRule{
			{
				ID:                "default",
				Windows:           []string{"main"},
				AllowedOrigins:    localOrigins,
				AllowedCommands:   mainAllowed,
				AllowGlobalBridge: true,
				DeniedCommands: []string{
					"plugin:fs|*",
					"plugin:dialog|*",
					"plugin:clipboard|*",
					"plugin:process|*",
					"plugin:opener|*",
					"plugin:shell|execute",
					"plugin:shell|spawn",
					"plugin:shell|kill",
					"plugin:shell|stdin_write",
				},
			},
			{
				ID:             "overview",
				Windows:        []string{"overview"},
				AllowedOrigins: localOrigins,
				AllowedCommands: []string{
					"plugin:event|*",
					"plugin:window|*",
					"plugin:app|version",
					"plugin:app|name",
					"plugin:path|*",
					"plugin:webview|*",
					"get_overview",
					"get_processes",
					"get_process_icons",
					"set_monitor_paused",
					"open_main_window",
					"hide_companion",
					"quit_app",
				},
				AllowGlobalBridge: true,
				DeniedCommands: []string{
					"plugin:fs|*",
					"plugin:shell|*",
					"plugin:opener|*",
					"plugin:dialog|*",
					"plugin:clipboard|*",
					"plugin:process|*",
					"kill_process",
					"read_preferences",
					"update_preferences",
					"configure_companion",
					"set_monitor_interval",
					"open_settings",
					"open_about",
				},
			},
			{
				ID:             "settings",
				Windows:        []string{"settings", "about"},
				AllowedOrigins: localOrigins,
				AllowedCommands: []string{
					"plugin:event|*",
					"plugin:app|version",
					"plugin:window|set_theme",
					"plugin:window|is_visible",
					"plugin:window|show",
					"plugin:window|hide",
					"plugin:window|set_focus",
					"plugin:window|close",
					"plugin:window|destroy",
					"plugin:window|set_close_listener",
					"plugin:window|exists",
					"plugin:window|title",
					"plugin:window|is_focused",
					"plugin:os|*",
					"read_preferences",
					"update_preferences",
					"settings_pane",
					"analytics_configured",
					"track_usage",
				},
				AllowGlobalBridge: true,
				DeniedCommands: []string{
					"plugin:fs|*",
					"plugin:shell|*",
					"plugin:opener|*",
					"plugin:dialog|*",
					"plugin:clipboard|*",
					"plugin:process|*",
					"kill_process",
					"get_processes",
					"get_overview",
					"configure_companion",
					"set_monitor_interval",
					"set_monitor_paused",
					"open_main_window",
					"quit_app",
				},
			},
		},
	}
}

type appEventEmitter struct {
	app    core.App
	target plugin.WindowEventController
}

func (e *appEventEmitter) Emit(event string, payload any) error {
	if e.app == nil {
		return fmt.Errorf("%s: event emitter app is nil", plugin.ErrCodeUnsupported)
	}
	return e.app.Emit(event, payload)
}

func (e *appEventEmitter) EmitTo(label string, event string, payload any) error {
	if e.target != nil {
		return e.target.EmitTo(label, event, payload)
	}
	if (label == "" || label == "*") && e.app != nil {
		return e.app.Emit(event, payload)
	}
	return fmt.Errorf("%s: emit_to unavailable", plugin.ErrCodeUnsupported)
}

// NewAppEventEmitter adapts core.App (and optional WindowEventController) into a plugin.EventEmitter.
func NewAppEventEmitter(app core.App) plugin.EventEmitter {
	if app == nil {
		return nil
	}
	if em, ok := app.(plugin.EventEmitter); ok {
		return em
	}
	ctrl, _ := app.(plugin.WindowEventController)
	return &appEventEmitter{app: app, target: ctrl}
}

func validateHTTPURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%s: empty URL", plugin.ErrCodeInvalidArgs)
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme == "" || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("%s: shell open only permits http:// or https:// URLs, got %q", plugin.ErrCodePermissionDenied, raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return trimmed, nil
	default:
		return "", fmt.Errorf("%s: shell open rejected scheme %q (only http/https allowed)", plugin.ErrCodePermissionDenied, u.Scheme)
	}
}

func registerScopedShellPlugin(r *ipc.Router, shellOpts ...plugin.ShellOption) error {
	tmp := ipc.NewRouter()
	opts := append([]plugin.ShellOption{plugin.WithShellPluginAllowFileScheme(false)}, shellOpts...)
	if err := plugin.RegisterOnRouter(tmp, plugin.NewShellPlugin(opts...)); err != nil {
		return err
	}
	inner := func(ctx context.Context, raw json.RawMessage) (any, error) {
		resp := tmp.Handle(ctx, core.InvokeRequest{
			ID:   "shell-inner",
			Cmd:  plugin.CmdShellOpen,
			Args: raw,
		})
		if !resp.OK {
			return nil, fmt.Errorf("%s", resp.Error)
		}
		return resp.Data, nil
	}

	r.Bind(plugin.CmdShellOpen, func(ctx context.Context, raw json.RawMessage) (any, error) {
		var target string
		trimmed := strings.TrimSpace(string(raw))
		if trimmed == "" || trimmed == "null" {
			return nil, fmt.Errorf("%s: shell open requires path", plugin.ErrCodeInvalidArgs)
		}
		if strings.HasPrefix(trimmed, "\"") {
			if err := json.Unmarshal(raw, &target); err != nil {
				return nil, fmt.Errorf("%s: invalid shell open path", plugin.ErrCodeInvalidArgs)
			}
		} else {
			var payload struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				return nil, fmt.Errorf("%s: invalid shell open payload", plugin.ErrCodeInvalidArgs)
			}
			target = payload.Path
		}
		if _, err := validateHTTPURL(target); err != nil {
			return nil, err
		}
		return inner(ctx, raw)
	})
	return nil
}

// RegisterSafePlugins registers only the scoped plugins required by NeoHtop
// (no plugin:fs, plugin:dialog, plugin:clipboard, plugin:process, or file:// shell).
func RegisterSafePlugins(r *ipc.Router, cfg core.Config, app core.App, emitter plugin.EventEmitter, shellOpts ...plugin.ShellOption) error {
	var appOpts []plugin.AppOption
	if cfg.ProductName != "" || cfg.Version != "" || cfg.Identifier != "" {
		appOpts = append(appOpts, plugin.WithAppPluginConfig(cfg))
	}
	var pathOpts []plugin.PathOption
	if cfg.Identifier != "" {
		pathOpts = append(pathOpts, plugin.WithPathAppIdentifier(cfg.Identifier))
	}

	var winOpts []plugin.WindowOption
	if ctrl, ok := app.(plugin.WindowController); ok {
		winOpts = append(winOpts, plugin.WithWindowPluginController(ctrl))
	}

	var evOpts []plugin.EventOption
	if emitter != nil {
		evOpts = append(evOpts, plugin.WithEventPluginEmitter(emitter))
	}

	plugins := []plugin.Plugin{
		plugin.NewAppPlugin(appOpts...),
		plugin.NewPathPlugin(pathOpts...),
		plugin.NewOSPlugin(),
		plugin.NewWindowPlugin(winOpts...),
		plugin.NewEventPlugin(evOpts...),
	}
	for _, p := range plugins {
		if err := plugin.RegisterOnRouter(r, p); err != nil {
			return err
		}
	}
	return registerScopedShellPlugin(r, shellOpts...)
}
