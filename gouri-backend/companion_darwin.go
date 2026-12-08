//go:build darwin

package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"sync"
	"time"
	"unsafe"

	"github.com/choism4/gouri/pkg/runtime/darwin"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const nsVariableStatusItemLength = -1.0

type CompanionManager struct {
	mu          sync.Mutex
	app         *darwin.App
	hub         *SamplingHub
	telemetry   *TelemetryService
	keepRunning bool
	hiddenAt    time.Time
	hasHidden   bool

	statusItem  pureobjc.ID
	trayTarget  pureobjc.ID
	trayMenu    pureobjc.ID
	trayEnabled bool
}

var (
	trayTargetOnce   sync.Once
	trayTargetClass  pureobjc.Class
	trayTargetMu     sync.RWMutex
	trayTargetOwners = map[pureobjc.ID]*CompanionManager{}
)

func NewCompanionManager(app *darwin.App, hub *SamplingHub, telemetry *TelemetryService) *CompanionManager {
	return &CompanionManager{
		app:       app,
		hub:       hub,
		telemetry: telemetry,
	}
}

// buildGhostTemplatePNG generates the exact 32x32 monochrome ghost silhouette
// from src-tauri/src/companion.rs for macOS NSStatusBar template rendering.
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

func ensureTrayTargetClass() pureobjc.Class {
	trayTargetOnce.Do(func() {
		_ = objc.LoadFrameworks()
		cls, err := pureobjc.RegisterClass(
			"NeoHtopTrayTarget",
			pureobjc.GetClass("NSObject"),
			nil,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objc.Sel("onTrayClick:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) {
						trayTargetMu.RLock()
						mgr := trayTargetOwners[self]
						trayTargetMu.RUnlock()
						if mgr != nil {
							go mgr.handleTrayLeftClick()
						}
					},
				},
				{
					Cmd: objc.Sel("onMenuOverview:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) {
						trayTargetMu.RLock()
						mgr := trayTargetOwners[self]
						trayTargetMu.RUnlock()
						if mgr != nil {
							go func() { _ = mgr.Show() }()
						}
					},
				},
				{
					Cmd: objc.Sel("onMenuOpenMain:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) {
						trayTargetMu.RLock()
						mgr := trayTargetOwners[self]
						trayTargetMu.RUnlock()
						if mgr != nil {
							go func() { _ = mgr.OpenMain() }()
						}
					},
				},
				{
					Cmd: objc.Sel("onMenuQuit:"),
					Fn: func(self pureobjc.ID, _cmd pureobjc.SEL, _sender pureobjc.ID) {
						trayTargetMu.RLock()
						mgr := trayTargetOwners[self]
						trayTargetMu.RUnlock()
						if mgr != nil && mgr.app != nil {
							go mgr.app.Quit()
						}
					},
				},
			},
		)
		if err == nil {
			trayTargetClass = cls
		}
	})
	return trayTargetClass
}

func (c *CompanionManager) handleTrayLeftClick() {
	if c.app == nil {
		return
	}
	if c.app.WindowIsVisible("overview") {
		c.Hide()
		return
	}
	c.mu.Lock()
	recent := c.hasHidden && time.Since(c.hiddenAt) < 200*time.Millisecond
	c.mu.Unlock()
	if !recent {
		_ = c.Show()
	}
}

func (c *CompanionManager) Configure(enabled bool, keepRunning bool) error {
	if c.app == nil {
		c.mu.Lock()
		c.keepRunning = enabled && keepRunning
		c.mu.Unlock()
		return nil
	}

	var configErr error
	objc.DispatchMainSync(func() {
		objc.AutoreleasePool(func() {
			c.mu.Lock()
			defer c.mu.Unlock()

			if enabled && c.statusItem == 0 {
				sbCls := objc.Class("NSStatusBar")
				if sbCls == 0 {
					return
				}
				sb := pureobjc.ID(sbCls).Send(objc.Sel("systemStatusBar"))
				if sb == 0 {
					return
				}
				item := sb.Send(objc.Sel("statusItemWithLength:"), float64(nsVariableStatusItemLength))
				if item == 0 {
					return
				}
				objc.Retain(item)

				targetCls := ensureTrayTargetClass()
				var target pureobjc.ID
				if targetCls != 0 {
					target = pureobjc.ID(targetCls).Send(objc.Sel("alloc")).Send(objc.Sel("init"))
					trayTargetMu.Lock()
					trayTargetOwners[target] = c
					trayTargetMu.Unlock()
				}

				btn := item.Send(objc.Sel("button"))
				if btn != 0 {
					pngBytes := buildGhostTemplatePNG()
					if nsDataCls := objc.Class("NSData"); nsDataCls != 0 && len(pngBytes) > 0 {
						nsData := pureobjc.ID(nsDataCls).Send(objc.Sel("dataWithBytes:length:"), uintptr(unsafe.Pointer(&pngBytes[0])), uintptr(len(pngBytes)))
						if nsImgCls := objc.Class("NSImage"); nsImgCls != 0 && nsData != 0 {
							nsImg := pureobjc.ID(nsImgCls).Send(objc.Sel("alloc")).Send(objc.Sel("initWithData:"), nsData)
							if nsImg != 0 {
								nsImg.Send(objc.Sel("setSize:"), objc.NSMakeSize(16, 16))
								nsImg.Send(objc.Sel("setTemplate:"), true)
								btn.Send(objc.Sel("setImage:"), nsImg)
								objc.Release(nsImg)
							}
						}
					}
					btn.Send(objc.Sel("setToolTip:"), objc.NSString("NeoHtop — system overview"))
					if target != 0 {
						btn.Send(objc.Sel("setTarget:"), target)
						btn.Send(objc.Sel("setAction:"), objc.Sel("onTrayClick:"))
					}
				}

				c.statusItem = item
				c.trayTarget = target
				c.trayEnabled = true
			} else if !enabled && c.statusItem != 0 {
				if sbCls := objc.Class("NSStatusBar"); sbCls != 0 {
					sb := pureobjc.ID(sbCls).Send(objc.Sel("systemStatusBar"))
					if sb != 0 {
						sb.Send(objc.Sel("removeStatusItem:"), c.statusItem)
					}
				}
				objc.Release(c.statusItem)
				c.statusItem = 0
				if c.trayTarget != 0 {
					trayTargetMu.Lock()
					delete(trayTargetOwners, c.trayTarget)
					trayTargetMu.Unlock()
					objc.Release(c.trayTarget)
					c.trayTarget = 0
				}
				c.trayEnabled = false
			}
			c.keepRunning = enabled && keepRunning
		})
	})
	return configErr
}

func (c *CompanionManager) KeepRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.keepRunning
}

func (c *CompanionManager) Hide() {
	if c.app != nil {
		_ = c.app.HideWindow("overview")
	}
	c.mu.Lock()
	c.hiddenAt = time.Now()
	c.hasHidden = true
	c.mu.Unlock()
	if c.app != nil {
		_ = c.app.EmitTo("overview", "companion-visibility", false)
	}
}

func (c *CompanionManager) Show() error {
	if c.app == nil {
		return errors.New("Overview window unavailable")
	}
	if !c.app.WindowExists("overview") {
		return errors.New("Overview window unavailable")
	}
	if err := c.app.ShowWindow("overview"); err != nil {
		return err
	}
	_ = c.app.FocusWindow("overview")
	if c.telemetry != nil {
		c.telemetry.Track("companion_open", nil)
	}
	return c.app.EmitTo("overview", "companion-visibility", true)
}

func (c *CompanionManager) OpenMain() error {
	c.Hide()
	if c.app == nil || !c.app.WindowExists("main") {
		return errors.New("Main window unavailable")
	}
	_ = c.app.UnminimizeWindow("main")
	if err := c.app.ShowWindow("main"); err != nil {
		return err
	}
	return c.app.FocusWindow("main")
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
		if c.app != nil {
			return c.app.EmitTo("main", "open-process", *target)
		}
		return nil
	}
	return c.OpenMain()
}
