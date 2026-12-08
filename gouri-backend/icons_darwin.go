//go:build darwin

package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/choism4/gouri/pkg/runtime/darwin/objc"
	pureobjc "github.com/ebitengine/purego/objc"
)

const (
	maxIconBatch      = 32
	maxIconCache      = 256
	maxIconImageBytes = 128 * 1024
	nsBitmapFilePNG   = 4
)

type cachedIcon struct {
	modTime time.Time
	hasMod  bool
	expires time.Time
	used    time.Time
	icon    *string
}

type IconCache struct {
	mu           sync.Mutex
	entries      map[string]*cachedIcon
	useMainQueue bool
}

func NewIconCache() *IconCache {
	return &IconCache{
		entries: make(map[string]*cachedIcon),
	}
}

// outerAppBundle returns the outermost .app bundle ancestor for an executable path,
// matching src-tauri/src/native_icons/mod.rs outer_app_bundle.
func outerAppBundle(executable string) string {
	if executable == "" {
		return ""
	}
	cur := filepath.Clean(executable)
	var outer string
	for {
		if strings.EqualFold(filepath.Ext(cur), ".app") {
			outer = cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return outer
}

func (c *IconCache) Resolve(executable string) *string {
	source := outerAppBundle(executable)
	if source == "" {
		return nil
	}
	st, err := os.Stat(source)
	if err != nil {
		return nil
	}
	modTime := st.ModTime()
	now := time.Now()

	c.mu.Lock()
	if entry, ok := c.entries[source]; ok && entry.hasMod && entry.modTime.Equal(modTime) && entry.expires.After(now) {
		entry.used = now
		icon := entry.icon
		c.mu.Unlock()
		return icon
	}
	c.mu.Unlock()

	var icon *string
	if c.useMainQueue {
		objc.DispatchMainSync(func() {
			icon = readNativeAppIconPNG(source)
		})
	} else {
		icon = readNativeAppIconPNG(source)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) >= maxIconCache {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range c.entries {
			if oldestKey == "" || v.used.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.used
			}
		}
		if oldestKey != "" {
			delete(c.entries, oldestKey)
		}
	}
	ttl := 60 * time.Second
	if icon != nil {
		ttl = 300 * time.Second
	}
	c.entries[source] = &cachedIcon{
		modTime: modTime,
		hasMod:  true,
		expires: now.Add(ttl),
		used:    now,
		icon:    icon,
	}
	return icon
}

var iconDrawMu sync.Mutex

// readNativeAppIconPNG fetches the real macOS app bundle icon via NSWorkspace.sharedWorkspace.iconForFile:
// and renders an exact 64x64 PNG data URL in 100% Pure Go (CGO_ENABLED=0) via purego.
func readNativeAppIconPNG(bundlePath string) *string {
	if err := objc.LoadFrameworks(); err != nil {
		return nil
	}
	// Pin goroutine to one OS thread for the entire push/pop lifetime of objc.AutoreleasePool.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	iconDrawMu.Lock()
	defer iconDrawMu.Unlock()

	var encoded string
	objc.AutoreleasePool(func() {
		wsCls := objc.Class("NSWorkspace")
		repCls := objc.Class("NSBitmapImageRep")
		ctxCls := objc.Class("NSGraphicsContext")
		if wsCls == 0 || repCls == 0 || ctxCls == 0 {
			return
		}
		ws := pureobjc.ID(wsCls).Send(objc.Sel("sharedWorkspace"))
		if ws == 0 {
			return
		}
		nsPath := objc.NSString(bundlePath)
		if nsPath == 0 {
			return
		}
		img := ws.Send(objc.Sel("iconForFile:"), nsPath)
		if img == 0 {
			return
		}

		const iconSize = 64
		rep := pureobjc.ID(repCls).Send(objc.Sel("alloc")).Send(
			objc.Sel("initWithBitmapDataPlanes:pixelsWide:pixelsHigh:bitsPerSample:samplesPerPixel:hasAlpha:isPlanar:colorSpaceName:bytesPerRow:bitsPerPixel:"),
			uintptr(0),
			uintptr(iconSize),
			uintptr(iconSize),
			uintptr(8),
			uintptr(4),
			true,
			false,
			objc.NSString("NSCalibratedRGBColorSpace"),
			uintptr(0),
			uintptr(0),
		)
		if rep == 0 {
			return
		}
		defer objc.Release(rep)

		gfx := pureobjc.ID(ctxCls).Send(objc.Sel("graphicsContextWithBitmapImageRep:"), rep)
		if gfx == 0 {
			return
		}
		pureobjc.ID(ctxCls).Send(objc.Sel("saveGraphicsState"))
		pureobjc.ID(ctxCls).Send(objc.Sel("setCurrentContext:"), gfx)
		dstRect := objc.NSMakeRect(0, 0, iconSize, iconSize)
		zeroRect := objc.NSMakeRect(0, 0, 0, 0)
		// NSCompositingOperationSourceOver = 2
		img.Send(objc.Sel("drawInRect:fromRect:operation:fraction:"), dstRect, zeroRect, uintptr(2), float64(1.0))
		gfx.Send(objc.Sel("flushGraphics"))
		pureobjc.ID(ctxCls).Send(objc.Sel("restoreGraphicsState"))

		pngData := rep.Send(objc.Sel("representationUsingType:properties:"), uintptr(nsBitmapFilePNG), pureobjc.ID(0))
		if pngData == 0 {
			return
		}
		length := objc.SendUintptr(pngData, objc.Sel("length"))
		if length == 0 || length > maxIconImageBytes {
			return
		}
		raw := make([]byte, length)
		pngData.Send(objc.Sel("getBytes:length:"), uintptr(unsafe.Pointer(&raw[0])), length)
		encoded = "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
	})
	if encoded == "" {
		return nil
	}
	return &encoded
}
