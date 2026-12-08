//go:build darwin

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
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

func (c *IconCache) lookupLocked(source string, modTime time.Time, now time.Time) (*string, bool) {
	if entry, ok := c.entries[source]; ok && entry.hasMod && entry.modTime.Equal(modTime) && entry.expires.After(now) {
		entry.used = now
		return entry.icon, true
	}
	return nil, false
}

func (c *IconCache) storeLocked(source string, modTime time.Time, now time.Time, icon *string) {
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
}

func (c *IconCache) Resolve(executable string) *string {
	res := c.ResolveBatch([]string{executable})
	return res[executable]
}

// ResolveBatch resolves icons for a batch of executables:
// 1. Returns cached hits immediately.
// 2. Deduplicates unique .app bundles.
// 3. Extracts PNG icons from .icns in Pure Go off the AppKit main thread first.
// 4. Batches any remaining Assets.car-only bundles into a single main-thread render pass.
func (c *IconCache) ResolveBatch(executables []string) map[string]*string {
	out := make(map[string]*string, len(executables))
	type missItem struct {
		source  string
		modTime time.Time
	}
	execToSource := make(map[string]string, len(executables))
	missesBySource := make(map[string]missItem)
	now := time.Now()

	c.mu.Lock()
	for _, exe := range executables {
		if exe == "" {
			continue
		}
		source := outerAppBundle(exe)
		if source == "" {
			out[exe] = nil
			continue
		}
		execToSource[exe] = source
		st, err := os.Stat(source)
		if err != nil {
			out[exe] = nil
			continue
		}
		modTime := st.ModTime()
		if icon, hit := c.lookupLocked(source, modTime, now); hit {
			out[exe] = icon
			continue
		}
		if _, exists := missesBySource[source]; !exists {
			missesBySource[source] = missItem{source: source, modTime: modTime}
		}
	}
	c.mu.Unlock()

	if len(missesBySource) > 0 {
		resolvedSources := make(map[string]*string, len(missesBySource))
		var appKitNeeded []string

		// Off-hot-path Pure Go .icns PNG extraction (no main-thread AppKit calls).
		for source := range missesBySource {
			if icon := readICNSIconPNG(source); icon != nil {
				resolvedSources[source] = icon
			} else {
				appKitNeeded = append(appKitNeeded, source)
			}
		}

		// Single batched AppKit render pass for bundles whose icons live only in Assets.car.
		if len(appKitNeeded) > 0 {
			if c.useMainQueue {
				objc.DispatchMainSync(func() {
					for _, source := range appKitNeeded {
						resolvedSources[source] = readNativeAppIconPNG(source)
					}
				})
			} else {
				for _, source := range appKitNeeded {
					resolvedSources[source] = readNativeAppIconPNG(source)
				}
			}
		}

		c.mu.Lock()
		for source, item := range missesBySource {
			icon := resolvedSources[source]
			c.storeLocked(source, item.modTime, now, icon)
		}
		c.mu.Unlock()

		for exe, source := range execToSource {
			if _, already := out[exe]; !already {
				out[exe] = resolvedSources[source]
			}
		}
	}

	return out
}

var iconFileXMLRe = regexp.MustCompile(`<key>\s*CFBundleIconFile\s*</key>\s*<string>\s*([^<]+?)\s*</string>`)

func readICNSIconPNG(bundlePath string) *string {
	resDir := filepath.Join(bundlePath, "Contents", "Resources")
	var candidates []string

	if plist, err := os.ReadFile(filepath.Join(bundlePath, "Contents", "Info.plist")); err == nil {
		if m := iconFileXMLRe.FindSubmatch(plist); len(m) == 2 {
			name := strings.TrimSpace(string(m[1]))
			if name != "" {
				if !strings.HasSuffix(strings.ToLower(name), ".icns") {
					name += ".icns"
				}
				candidates = append(candidates, filepath.Join(resDir, name))
			}
		}
	}
	if matches, err := filepath.Glob(filepath.Join(resDir, "*.icns")); err == nil {
		candidates = append(candidates, matches...)
	}

	seen := make(map[string]struct{}, len(candidates))
	for _, path := range candidates {
		if _, dup := seen[path]; dup {
			continue
		}
		seen[path] = struct{}{}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if pngData := extractBestPNGFromICNS(raw); len(pngData) > 0 && len(pngData) <= maxIconImageBytes {
			encoded := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngData)
			return &encoded
		}
	}
	return nil
}

// extractBestPNGFromICNS extracts an embedded PNG icon chunk from an Apple .icns file,
// preferring 64x64/128x128 sizes and downscaling oversized PNGs to 64x64 in Pure Go.
func extractBestPNGFromICNS(data []byte) []byte {
	if len(data) < 8 || string(data[0:4]) != "icns" {
		return nil
	}
	preferred := map[string]int{
		"icp6": 1, // 64x64 PNG
		"ic11": 2, // 32x32@2x (64x64) PNG
		"ic07": 3, // 128x128 PNG
		"ic12": 4, // 64x64@2x (128x128) PNG
		"icp5": 5, // 32x32 PNG
		"ic08": 6, // 256x256 PNG
		"ic13": 7, // 128x128@2x PNG
	}
	pngSig := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}

	bestRank := 999
	var bestChunk []byte
	pos := 8
	for pos+8 <= len(data) {
		tag := string(data[pos : pos+4])
		size := int(binary.BigEndian.Uint32(data[pos+4 : pos+8]))
		if size < 8 || pos+size > len(data) {
			break
		}
		payload := data[pos+8 : pos+size]
		if rank, ok := preferred[tag]; ok && bytes.HasPrefix(payload, pngSig) {
			if rank < bestRank {
				bestRank = rank
				bestChunk = payload
			}
		}
		pos += size
	}
	if len(bestChunk) == 0 {
		return nil
	}
	if len(bestChunk) <= 48*1024 {
		return bestChunk
	}
	// Downscale large PNG chunks cleanly to 64x64 so IPC payloads remain small.
	src, err := png.Decode(bytes.NewReader(bestChunk))
	if err != nil {
		return nil
	}
	dst := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	sb := src.Bounds()
	if sb.Dx() == 64 && sb.Dy() == 64 {
		draw.Draw(dst, dst.Bounds(), src, sb.Min, draw.Src)
	} else {
		for y := 0; y < 64; y++ {
			sy := sb.Min.Y + y*sb.Dy()/64
			for x := 0; x < 64; x++ {
				sx := sb.Min.X + x*sb.Dx()/64
				dst.Set(x, y, src.At(sx, sy))
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil
	}
	return buf.Bytes()
}

var iconDrawMu sync.Mutex

// readNativeAppIconPNG fetches the real macOS app bundle icon via NSWorkspace.sharedWorkspace.iconForFile:
// and renders an exact 64x64 PNG data URL in 100% Pure Go (CGO_ENABLED=0) via purego.
func readNativeAppIconPNG(bundlePath string) *string {
	if err := objc.LoadFrameworks(); err != nil {
		return nil
	}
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
