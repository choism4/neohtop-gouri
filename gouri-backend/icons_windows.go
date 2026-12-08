//go:build windows

package main

import (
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

func (c *IconCache) Resolve(_ string) *string {
	return nil
}

func (c *IconCache) ResolveBatch(executables []string) map[string]*string {
	out := make(map[string]*string, len(executables))
	for _, exe := range executables {
		if exe != "" {
			out[exe] = nil
		}
	}
	return out
}
