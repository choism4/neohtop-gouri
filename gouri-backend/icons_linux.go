//go:build linux

package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxIconBatch      = 32
	maxIconImageBytes = 128 * 1024
)

type IconCache struct {
	mu           sync.Mutex
	entries      map[string]*string
	useMainQueue bool
}

func NewIconCache() *IconCache {
	return &IconCache{
		entries: make(map[string]*string),
	}
}

func (c *IconCache) Resolve(executable string) *string {
	if executable == "" {
		return nil
	}
	base := strings.ToLower(filepath.Base(executable))
	c.mu.Lock()
	if icon, ok := c.entries[base]; ok {
		c.mu.Unlock()
		return icon
	}
	c.mu.Unlock()

	var icon *string
	searchDirs := []string{
		"/usr/share/icons/hicolor/64x64/apps",
		"/usr/share/icons/hicolor/48x48/apps",
		"/usr/share/icons/hicolor/128x128/apps",
		"/usr/share/pixmaps",
	}
	for _, dir := range searchDirs {
		p := filepath.Join(dir, base+".png")
		if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 && len(raw) <= maxIconImageBytes {
			encoded := "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
			icon = &encoded
			break
		}
	}

	c.mu.Lock()
	if len(c.entries) < 256 {
		c.entries[base] = icon
	}
	c.mu.Unlock()
	return icon
}

func (c *IconCache) ResolveBatch(executables []string) map[string]*string {
	out := make(map[string]*string, len(executables))
	for _, exe := range executables {
		if exe == "" {
			continue
		}
		if _, seen := out[exe]; !seen {
			out[exe] = c.Resolve(exe)
		}
	}
	return out
}
