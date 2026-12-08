package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
	"time"

	"github.com/choism4/gouri/pkg/core"
	"github.com/choism4/gouri/pkg/plugin"
)

type rect2D struct {
	X, Y, W, H float64
}

type CompanionManager struct {
	mu          sync.Mutex
	app         core.App
	hub         *SamplingHub
	telemetry   *TelemetryService
	keepRunning bool
	hiddenAt    time.Time
	hasHidden   bool
	tray        companionTrayState
}

func NewCompanionManager(app core.App, hub *SamplingHub, telemetry *TelemetryService) *CompanionManager {
	return &CompanionManager{
		app:       app,
		hub:       hub,
		telemetry: telemetry,
	}
}

// buildGhostTemplatePNG generates the exact 32x32 monochrome ghost silhouette
// from src-tauri/src/companion.rs for menu-bar template rendering.
func buildGhostTemplatePNG() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			dx := x - 16
			dy := y - 13
			head := dx*dx+dy*dy <= 100 && y <= 14
			body := x >= 6 && x < 26 && y >= 13 && y < 26
			hem := x >= 6 && x < 26 && y >= 26 && y < 29 && ((x-6)/4)%2 == 0
			eye := ((x >= 10 && x < 13) || (x >= 19 && x < 22)) && y >= 12 && y < 17
			if (head || body || hem) && !eye {
				img.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// ComputeOverviewOrigin computes Cocoa bottom-left screen coordinates (in points)
// for the overview popover anchored beneath the status bar icon, clamped to screen bounds.
func ComputeOverviewOrigin(screenFrame, visibleFrame rect2D, panelW, panelH int, anchor *rect2D) (int, int) {
	pw := float64(panelW)
	ph := float64(panelH)
	var x, y float64
	if anchor != nil && anchor.W > 0 {
		x = anchor.X + anchor.W/2.0 - pw/2.0
		if anchor.Y-ph >= visibleFrame.Y {
			y = anchor.Y - ph
		} else if anchor.Y+anchor.H+ph <= screenFrame.Y+screenFrame.H {
			y = anchor.Y + anchor.H
		} else {
			y = visibleFrame.Y
		}
	} else {
		x = visibleFrame.X + visibleFrame.W - pw - 8.0
		y = visibleFrame.Y + visibleFrame.H - ph - 4.0
	}

	minX := screenFrame.X
	maxX := screenFrame.X + screenFrame.W - pw
	if maxX < minX {
		maxX = minX
	}
	if x < minX {
		x = minX
	} else if x > maxX {
		x = maxX
	}

	minY := visibleFrame.Y
	maxY := visibleFrame.Y + visibleFrame.H - ph
	if maxY < minY {
		maxY = minY
	}
	if y < minY {
		y = minY
	} else if y > maxY {
		y = maxY
	}

	return int(math.Round(x)), int(math.Round(y))
}

func (c *CompanionManager) handleTrayLeftClick() {
	if c.app == nil {
		return
	}
	if vc, ok := c.app.(plugin.WindowVisibilityController); ok {
		if visible, err := vc.IsWindowVisible("overview"); err == nil && visible {
			c.Hide()
			return
		}
	}
	c.mu.Lock()
	recent := c.hasHidden && time.Since(c.hiddenAt) < 200*time.Millisecond
	c.mu.Unlock()
	if !recent {
		_ = c.Show()
	}
}

func (c *CompanionManager) Configure(enabled bool, keepRunning bool) error {
	return c.configurePlatform(enabled, keepRunning)
}

func (c *CompanionManager) KeepRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keepRunning
}

func (c *CompanionManager) Hide() {
	if ctrl := appWindowController(c.app); ctrl != nil {
		_ = ctrl.HideWindow("overview")
	}
	c.mu.Lock()
	c.hiddenAt = time.Now()
	c.hasHidden = true
	c.mu.Unlock()
	_ = appEmitTo(c.app, "overview", "companion-visibility", false)
}

func (c *CompanionManager) Show() error {
	ctrl := appWindowController(c.app)
	if ctrl == nil || !ctrl.WindowExists("overview") {
		return errors.New("Overview window unavailable")
	}
	c.positionOverview()
	if err := ctrl.ShowWindow("overview"); err != nil {
		return err
	}
	if fc, ok := c.app.(plugin.WindowFocusController); ok {
		_ = fc.FocusWindow("overview")
	}
	if c.telemetry != nil {
		c.telemetry.Track("companion_open", nil)
	}
	return appEmitTo(c.app, "overview", "companion-visibility", true)
}

func (c *CompanionManager) OpenMain() error {
	c.Hide()
	ctrl := appWindowController(c.app)
	if ctrl == nil || !ctrl.WindowExists("main") {
		return errors.New("Main window unavailable")
	}
	if sc, ok := c.app.(plugin.WindowStateController); ok {
		_ = sc.UnminimizeWindow("main")
	}
	if err := ctrl.ShowWindow("main"); err != nil {
		return err
	}
	if fc, ok := c.app.(plugin.WindowFocusController); ok {
		return fc.FocusWindow("main")
	}
	return nil
}

func (c *CompanionManager) OpenMainWithProcess(target *ProcessTarget) error {
	if target != nil {
		frame := c.hub.LatestFrame()
		if frame == nil {
			return errors.New("No process readings yet")
		}
		found := false
		for _, p := range frame.Processes {
			if p.PID == target.PID && p.StartTime == target.StartTime {
				found = true
				break
			}
		}
		if !found {
			return errors.New("This process is no longer available")
		}
		if err := c.OpenMain(); err != nil {
			return err
		}
		return appEmitTo(c.app, "main", "open-process", *target)
	}
	return c.OpenMain()
}
