//go:build darwin

package main

import (
	"runtime"
	"sync"
	"unsafe"

	"github.com/choism4/gouri/pkg/plugin"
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
		_ = loadObjCFrameworks()
		cls, err := pureobjc.RegisterClass(
			"NeoHtopTrayTarget",
			pureobjc.GetClass("NSObject"),
			nil,
			nil,
			[]pureobjc.MethodDef{
				{
					Cmd: objcSel("onTrayClick:"),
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
					Cmd: objcSel("onMenuOverview:"),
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
					Cmd: objcSel("onMenuOpenMain:"),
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
					Cmd: objcSel("onMenuQuit:"),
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
	menuCls := pureobjc.ID(objcClass("NSMenu"))
	itemCls := pureobjc.ID(objcClass("NSMenuItem"))
	if menuCls == 0 || itemCls == 0 {
		return 0
	}
	menu := menuCls.Send(objcSel("alloc")).Send(objcSel("initWithTitle:"), objcNSString("NeoHtop"))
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
	initItemSel := objcSel("initWithTitle:action:keyEquivalent:")
	setTargetSel := objcSel("setTarget:")
	addItemSel := objcSel("addItem:")
	allocSel := objcSel("alloc")

	for i, e := range entries {
		if i == 2 {
			if sep := itemCls.Send(objcSel("separatorItem")); sep != 0 {
				menu.Send(addItemSel, sep)
			}
		}
		nsItem := itemCls.Send(allocSel).Send(
			initItemSel,
			objcNSString(e.title),
			objcSel(e.sel),
			objcNSString(""),
		)
		if nsItem != 0 {
			if target != 0 {
				nsItem.Send(setTargetSel, target)
			}
			menu.Send(addItemSel, nsItem)
			objcRelease(nsItem)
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
	nsAppCls := objcClass("NSApplication")
	if nsAppCls == 0 {
		return false
	}
	nsApp := pureobjc.ID(nsAppCls).Send(objcSel("sharedApplication"))
	if nsApp == 0 {
		return false
	}
	ev := nsApp.Send(objcSel("currentEvent"))
	if ev == 0 {
		return false
	}
	evType := objcSendUintptr(ev, objcSel("type"))
	modFlags := objcSendUintptr(ev, objcSel("modifierFlags"))
	isRight := evType == nsEventTypeRightMouseDown || evType == nsEventTypeRightMouseUp || (modFlags&nsEventModifierFlagControl) != 0
	if !isRight {
		return false
	}

	popSel := objcSel("popUpStatusItemMenu:")
	if objcRespondsToSelector(item, popSel) {
		item.Send(popSel, menu)
		return true
	}
	if btn := item.Send(objcSel("button")); btn != 0 {
		bounds := objcSendRect(btn, objcSel("bounds"))
		menu.Send(
			objcSel("popUpMenuPositioningItem:atLocation:inView:"),
			pureobjc.ID(0),
			makeObjCPoint(0, bounds.Size.Height+4),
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

	objcDispatchMainSync(func() {
		objcAutoreleasePool(func() {
			c.mu.Lock()
			defer c.mu.Unlock()

			if enabled && c.tray.statusItem == 0 {
				sbCls := objcClass("NSStatusBar")
				if sbCls == 0 {
					return
				}
				sb := pureobjc.ID(sbCls).Send(objcSel("systemStatusBar"))
				if sb == 0 {
					return
				}
				item := sb.Send(objcSel("statusItemWithLength:"), float64(nsVariableStatusItemLength))
				if item == 0 {
					return
				}
				objcRetain(item)

				targetCls := ensureTrayTargetClass()
				var target pureobjc.ID
				if targetCls != 0 {
					target = pureobjc.ID(targetCls).Send(objcSel("alloc")).Send(objcSel("init"))
					trayTargetMu.Lock()
					trayTargetOwners[target] = c
					trayTargetMu.Unlock()
				}

				trayMenu := buildDarwinTrayMenu(target)

				btn := item.Send(objcSel("button"))
				if btn != 0 {
					pngBytes := buildGhostTemplatePNG()
					if nsDataCls := objcClass("NSData"); nsDataCls != 0 && len(pngBytes) > 0 {
						nsData := pureobjc.ID(nsDataCls).Send(objcSel("dataWithBytes:length:"), unsafe.Pointer(&pngBytes[0]), uintptr(len(pngBytes)))
						runtime.KeepAlive(pngBytes)
						if nsImgCls := objcClass("NSImage"); nsImgCls != 0 && nsData != 0 {
							nsImg := pureobjc.ID(nsImgCls).Send(objcSel("alloc")).Send(objcSel("initWithData:"), nsData)
							if nsImg != 0 {
								nsImg.Send(objcSel("setSize:"), makeObjCSize(16, 16))
								nsImg.Send(objcSel("setTemplate:"), true)
								btn.Send(objcSel("setImage:"), nsImg)
								objcRelease(nsImg)
							}
						}
					}
					btn.Send(objcSel("setToolTip:"), objcNSString("NeoHtop — system overview"))
					if target != 0 {
						btn.Send(objcSel("setTarget:"), target)
						btn.Send(objcSel("setAction:"), objcSel("onTrayClick:"))
						btn.Send(objcSel("sendActionOn:"), nsEventMaskLeftMouseUp|nsEventMaskRightMouseUp)
					}
				}

				c.tray.statusItem = item
				c.tray.trayTarget = target
				c.tray.trayMenu = trayMenu
				c.tray.trayEnabled = true
			} else if !enabled && c.tray.statusItem != 0 {
				if sbCls := objcClass("NSStatusBar"); sbCls != 0 {
					sb := pureobjc.ID(sbCls).Send(objcSel("systemStatusBar"))
					if sb != 0 {
						sb.Send(objcSel("removeStatusItem:"), c.tray.statusItem)
					}
				}
				objcRelease(c.tray.statusItem)
				c.tray.statusItem = 0
				if c.tray.trayMenu != 0 {
					objcRelease(c.tray.trayMenu)
					c.tray.trayMenu = 0
				}
				if c.tray.trayTarget != 0 {
					trayTargetMu.Lock()
					delete(trayTargetOwners, c.tray.trayTarget)
					trayTargetMu.Unlock()
					objcRelease(c.tray.trayTarget)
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
	objcDispatchMainSync(func() {
		objcAutoreleasePool(func() {
			c.mu.Lock()
			item := c.tray.statusItem
			c.mu.Unlock()

			var anchor *rect2D
			var screen pureobjc.ID

			if item != 0 {
				if btn := item.Send(objcSel("button")); btn != 0 {
					btnWin := btn.Send(objcSel("window"))
					if btnWin != 0 {
						btnBounds := objcSendRect(btn, objcSel("bounds"))
						winRect := pureobjc.Send[objcRect](btn, objcSel("convertRect:toView:"), btnBounds, pureobjc.ID(0))
						scrRect := objcSendRectWithRect(btnWin, objcSel("convertRectToScreen:"), winRect)
						if scrRect.Size.Width > 0 {
							anchor = &rect2D{
								X: scrRect.Origin.X,
								Y: scrRect.Origin.Y,
								W: scrRect.Size.Width,
								H: scrRect.Size.Height,
							}
						}
						screen = btnWin.Send(objcSel("screen"))
					}
				}
			}

			if screen == 0 {
				if scrCls := objcClass("NSScreen"); scrCls != 0 {
					screen = pureobjc.ID(scrCls).Send(objcSel("mainScreen"))
				}
			}
			if screen == 0 {
				return
			}
			scrFrame := objcSendRect(screen, objcSel("frame"))
			visFrame := objcSendRect(screen, objcSel("visibleFrame"))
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
