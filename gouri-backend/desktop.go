//go:build darwin

package main

import (
	"errors"
	"sync"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/runtime/darwin"
)

type DesktopController struct {
	mu        sync.Mutex
	pane      string
	app       *darwin.App
	companion *CompanionManager
	telemetry *TelemetryService
}

func NewDesktopController(app *darwin.App, companion *CompanionManager, telemetry *TelemetryService) *DesktopController {
	return &DesktopController{
		app:       app,
		companion: companion,
		telemetry: telemetry,
	}
}

func (d *DesktopController) showAuxiliary(label string) error {
	if d.companion != nil {
		d.companion.Hide()
	}
	if d.app == nil || !d.app.WindowExists(label) {
		return errors.New("Window unavailable")
	}
	_ = d.app.UnminimizeWindow(label)
	if err := d.app.ShowWindow(label); err != nil {
		return err
	}
	return d.app.FocusWindow(label)
}

func (d *DesktopController) OpenSettings(pane *string) error {
	if pane != nil {
		p := *pane
		if p == "general" || p == "appearance" || p == "privacy" {
			d.mu.Lock()
			d.pane = p
			d.mu.Unlock()
			if d.app != nil {
				_ = d.app.EmitTo("settings", "settings-pane", p)
			}
		}
	}
	if d.telemetry != nil {
		d.telemetry.Track("settings_open", nil)
	}
	return d.showAuxiliary("settings")
}

func (d *DesktopController) SettingsPane() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pane
}

func (d *DesktopController) OpenAbout(check bool) error {
	if err := d.showAuxiliary("about"); err != nil {
		return err
	}
	if check && d.app != nil {
		return d.app.EmitTo("about", "check-updates", nil)
	}
	return nil
}

func buildNeoHtopMenu() []core.MenuItem {
	sep := core.MenuItem{Role: "separator"}
	return []core.MenuItem{
		{
			Label: "NeoHtop",
			Submenu: []core.MenuItem{
				{ID: "app-about", Label: "About NeoHtop"},
				{ID: "app-updates", Label: "Check for Updates…"},
				sep,
				{ID: "app-settings", Label: "Settings…", Accelerator: "CmdOrCtrl+,"},
				sep,
				{Role: "hide", Label: "Hide NeoHtop", Accelerator: "CmdOrCtrl+H"},
				{Role: "hideOthers", Label: "Hide Others", Accelerator: "CmdOrCtrl+Alt+H"},
				{Role: "showAll", Label: "Show All"},
				sep,
				{Role: "quit", Label: "Quit NeoHtop", Accelerator: "CmdOrCtrl+Q"},
			},
		},
		{
			Label: "Edit",
			Submenu: []core.MenuItem{
				{Role: "undo", Label: "Undo", Accelerator: "CmdOrCtrl+Z"},
				{Role: "redo", Label: "Redo", Accelerator: "CmdOrCtrl+Shift+Z"},
				sep,
				{Role: "cut", Label: "Cut", Accelerator: "CmdOrCtrl+X"},
				{Role: "copy", Label: "Copy", Accelerator: "CmdOrCtrl+C"},
				{Role: "paste", Label: "Paste", Accelerator: "CmdOrCtrl+V"},
				{Role: "selectAll", Label: "Select All", Accelerator: "CmdOrCtrl+A"},
			},
		},
		{
			Label: "View",
			Submenu: []core.MenuItem{
				{ID: "view-list", Label: "Process List"},
				{ID: "view-tree", Label: "Process Tree"},
				sep,
				{ID: "view-overview", Label: "Menu-bar Overview"},
				{ID: "view-appearance", Label: "Appearance…"},
			},
		},
		{
			Label: "Window",
			Submenu: []core.MenuItem{
				{Role: "minimize", Label: "Minimize", Accelerator: "CmdOrCtrl+M"},
				{Role: "close", Label: "Close Window", Accelerator: "CmdOrCtrl+W"},
			},
		},
	}
}

func (d *DesktopController) HandleMenuEvent(id string) {
	switch id {
	case "app-settings":
		_ = d.OpenSettings(nil)
	case "app-about":
		_ = d.OpenAbout(false)
	case "app-updates":
		_ = d.OpenAbout(true)
	case "view-appearance":
		p := "appearance"
		_ = d.OpenSettings(&p)
	case "view-overview":
		if d.companion != nil {
			_ = d.companion.Show()
		}
	case "view-list", "view-tree":
		if d.companion != nil {
			if err := d.companion.OpenMain(); err == nil && d.app != nil {
				_ = d.app.EmitTo("main", "app-command", id)
			}
		}
	}
}
