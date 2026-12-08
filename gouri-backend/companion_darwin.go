//go:build darwin

package main

import (
	"sync"
	"unsafe"

	"github.com/choism4/gouri/pkg/plugin"
	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	nsVariableStatusItemLength = -1.0
	nsEventTypeRightMouseDown  = uintptr(3)
	nsEventTypeRightMouseUp    = uintptr(4)
	nsEventMaskLeftMouseUp     = uintptr(1 << 2)
	nsEventMaskRightMouseUp    = uintptr(1 << 4)
	nsEventModifierFlagControl = uintptr(1 << 18)
)

type companionTrayState struct {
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
						if mgr == nil {
							return
						}
						if mgr.handleTrayRightClickOnMain() {
							return
						}
						go mgr.handleTrayLeftClick()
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

func buildDarwinTrayMenu(target pureobjc.ID) pureobjc.ID {
	menuCls := pureobjc.ID(objc.Class("NSMenu"))
	itemCls := pureobjc.ID(objc.Class("NSMenuItem"))
	if menuCls == 0 || itemCls == 0 {
		return 0
	}
	menu := menuCls.Send(objc.Sel("alloc")).Send(objc.Sel("initWithTitle:"), objc.NSString("NeoHtop"))
	if menu == 0 {
		return 0
	}

	entries := []struct {
		title string
		sel   string
	}{
		{"Show overview", "onMenuOverview:"},
		{"Open NeoHtop", "onMenuOpenMain:"},
		{"Quit NeoHtop", "onMenuQuit:"},
	}
	initItemSel := objc.Sel("initWithTitle:action:keyEquivalent:")
	setTargetSel := objc.Sel("setTarget:")
	addItemSel := objc.Sel("addItem:")
	allocSel := objc.Sel("alloc")

	for i, e := range entries {
		if i == 2 {
			if sep := itemCls.Send(objc.Sel("separatorItem")); sep != 0 {
				menu.Send(addItemSel, sep)
			}
		}
		nsItem := itemCls.Send(allocSel).Send(
			initItemSel,
			objc.NSString(e.title),
			objc.Sel(e.sel),
			objc.NSString(""),
		)
		if nsItem != 0 {
			if target != 0 {
				nsItem.Send(setTargetSel, target)
			}
			menu.Send(addItemSel, nsItem)
			objc.Release(nsItem)
		}
	}
	return menu
}

func (c *CompanionManager) handleTrayRightClickOnMain() bool {
	c.mu.Lock()
	item := c.tray.statusItem
	menu := c.tray.trayMenu
	c.mu.Unlock()
	if item == 0 || menu == 0 {
		return false
	}
	nsAppCls := objc.Class("NSApplication")
	if nsAppCls == 0 {
		return false
	}
	nsApp := pureobjc.ID(nsAppCls).Send(objc.Sel("sharedApplication"))
	if nsApp == 0 {
		return false
	}
	ev := nsApp.Send(objc.Sel("currentEvent"))
	if ev == 0 {
		return false
	}
	evType := objc.SendUintptr(ev, objc.Sel("type"))
	modFlags := objc.SendUintptr(ev, objc.Sel("modifierFlags"))
	isRight := evType == nsEventTypeRightMouseDown || evType == nsEventTypeRightMouseUp || (modFlags&nsEventModifierFlagControl) != 0
	if !isRight {
		return false
	}

	popSel := objc.Sel("popUpStatusItemMenu:")
	if objc.RespondsToSelector(item, popSel) {
		item.Send(popSel, menu)
		return true
	}
	if btn := item.Send(objc.Sel("button")); btn != 0 {
		bounds := objc.SendRect(btn, objc.Sel("bounds"))
		menu.Send(
			objc.Sel("popUpMenuPositioningItem:atLocation:inView:"),
			pureobjc.ID(0),
			objc.NSMakePoint(0, bounds.Size.Height+4),
			btn,
		)
	}
	return true
}

func (c *CompanionManager) configurePlatform(enabled bool, keepRunning bool) error {
	if c.app == nil {
		c.mu.Lock()
		c.keepRunning = false
		c.mu.Unlock()
		return nil
	}

	objc.DispatchMainSync(func() {
		objc.AutoreleasePool(func() {
			c.mu.Lock()
			defer c.mu.Unlock()

			if enabled && c.tray.statusItem == 0 {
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

				trayMenu := buildDarwinTrayMenu(target)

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
						btn.Send(objc.Sel("sendActionOn:"), nsEventMaskLeftMouseUp|nsEventMaskRightMouseUp)
					}
				}

				c.tray.statusItem = item
				c.tray.trayTarget = target
				c.tray.trayMenu = trayMenu
				c.tray.trayEnabled = true
			} else if !enabled && c.tray.statusItem != 0 {
				if sbCls := objc.Class("NSStatusBar"); sbCls != 0 {
					sb := pureobjc.ID(sbCls).Send(objc.Sel("systemStatusBar"))
					if sb != 0 {
						sb.Send(objc.Sel("removeStatusItem:"), c.tray.statusItem)
					}
				}
				objc.Release(c.tray.statusItem)
				c.tray.statusItem = 0
				if c.tray.trayMenu != 0 {
					objc.Release(c.tray.trayMenu)
					c.tray.trayMenu = 0
				}
				if c.tray.trayTarget != 0 {
					trayTargetMu.Lock()
					delete(trayTargetOwners, c.tray.trayTarget)
					trayTargetMu.Unlock()
					objc.Release(c.tray.trayTarget)
					c.tray.trayTarget = 0
				}
				c.tray.trayEnabled = false
			}
			c.keepRunning = enabled && keepRunning && c.tray.statusItem != 0
		})
	})
	return nil
}

func (c *CompanionManager) positionOverview() {
	geom, ok := c.app.(plugin.WindowGeometryController)
	if !ok {
		return
	}
	panelW, panelH := 400, 600
	if mc, ok := c.app.(plugin.WindowMetricsController); ok {
		if w, h, err := mc.WindowOuterSize("overview"); err == nil && w > 0 && h > 0 {
			panelW, panelH = w, h
		}
	}

	var x, y int
	var hasPos bool
	objc.DispatchMainSync(func() {
		objc.AutoreleasePool(func() {
			c.mu.Lock()
			item := c.tray.statusItem
			c.mu.Unlock()

			var anchor *rect2D
			var screen pureobjc.ID

			if item != 0 {
				if btn := item.Send(objc.Sel("button")); btn != 0 {
					btnWin := btn.Send(objc.Sel("window"))
					if btnWin != 0 {
						btnBounds := objc.SendRect(btn, objc.Sel("bounds"))
						winRect := pureobjc.Send[objc.NSRect](btn, objc.Sel("convertRect:toView:"), btnBounds, pureobjc.ID(0))
						scrRect := objc.SendRectWithRect(btnWin, objc.Sel("convertRectToScreen:"), winRect)
						if scrRect.Size.Width > 0 {
							anchor = &rect2D{
								X: scrRect.Origin.X,
								Y: scrRect.Origin.Y,
								W: scrRect.Size.Width,
								H: scrRect.Size.Height,
							}
						}
						screen = btnWin.Send(objc.Sel("screen"))
					}
				}
			}

			if screen == 0 {
				if scrCls := objc.Class("NSScreen"); scrCls != 0 {
					screen = pureobjc.ID(scrCls).Send(objc.Sel("mainScreen"))
				}
			}
			if screen == 0 {
				return
			}
			scrFrame := objc.SendRect(screen, objc.Sel("frame"))
			visFrame := objc.SendRect(screen, objc.Sel("visibleFrame"))
			x, y = ComputeOverviewOrigin(
				rect2D{scrFrame.Origin.X, scrFrame.Origin.Y, scrFrame.Size.Width, scrFrame.Size.Height},
				rect2D{visFrame.Origin.X, visFrame.Origin.Y, visFrame.Size.Width, visFrame.Size.Height},
				panelW,
				panelH,
				anchor,
			)
			hasPos = true
		})
	})

	if hasPos {
		_ = geom.SetWindowPosition("overview", x, y)
	}
}
