//go:build darwin

package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	cfStringEncodingUTF8 = 0x08000100
	cfNumberSInt64Type   = 4
	cfNumberFloat64Type  = 6
)

var (
	iokitOnce             sync.Once
	iokitReady            bool
	fnIOServiceMatching   func(name *byte) uintptr
	fnIOServiceGetMatch   func(mainPort uint32, matching uintptr, existing *uint32) int32
	fnIOIteratorNext      func(iterator uint32) uint32
	fnIOObjectRelease     func(object uint32) int32
	fnIORegGetID          func(entry uint32, entryID *uint64) int32
	fnIORegCreateProp     func(entry uint32, key uintptr, allocator uintptr, options uint32) uintptr
	fnIORegGetName        func(entry uint32, name *byte) int32
	fnCFStringCreateUTF8  func(alloc uintptr, cStr *byte, encoding uint32) uintptr
	fnCFStringGetCString  func(theString uintptr, buffer *byte, bufferSize int64, encoding uint32) bool
	fnCFDictionaryGetVal  func(theDict uintptr, key uintptr) uintptr
	fnCFNumberGetValue    func(number uintptr, theType int32, valuePtr unsafe.Pointer) bool
	fnCFGetTypeID         func(cf uintptr) uintptr
	fnCFStringGetTypeID   func() uintptr
	fnCFDictGetTypeID     func() uintptr
	fnCFNumberGetTypeID   func() uintptr
	fnCFRelease           func(cf uintptr)
)

func initIOKit() bool {
	iokitOnce.Do(func() {
		ioLib, err := purego.Dlopen("/System/Library/Frameworks/IOKit.framework/IOKit", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		cfLib, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&fnIOServiceMatching, ioLib, "IOServiceMatching")
		purego.RegisterLibFunc(&fnIOServiceGetMatch, ioLib, "IOServiceGetMatchingServices")
		purego.RegisterLibFunc(&fnIOIteratorNext, ioLib, "IOIteratorNext")
		purego.RegisterLibFunc(&fnIOObjectRelease, ioLib, "IOObjectRelease")
		purego.RegisterLibFunc(&fnIORegGetID, ioLib, "IORegistryEntryGetRegistryEntryID")
		purego.RegisterLibFunc(&fnIORegCreateProp, ioLib, "IORegistryEntryCreateCFProperty")
		purego.RegisterLibFunc(&fnIORegGetName, ioLib, "IORegistryEntryGetName")

		purego.RegisterLibFunc(&fnCFStringCreateUTF8, cfLib, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&fnCFStringGetCString, cfLib, "CFStringGetCString")
		purego.RegisterLibFunc(&fnCFDictionaryGetVal, cfLib, "CFDictionaryGetValue")
		purego.RegisterLibFunc(&fnCFNumberGetValue, cfLib, "CFNumberGetValue")
		purego.RegisterLibFunc(&fnCFGetTypeID, cfLib, "CFGetTypeID")
		purego.RegisterLibFunc(&fnCFStringGetTypeID, cfLib, "CFStringGetTypeID")
		purego.RegisterLibFunc(&fnCFDictGetTypeID, cfLib, "CFDictionaryGetTypeID")
		purego.RegisterLibFunc(&fnCFNumberGetTypeID, cfLib, "CFNumberGetTypeID")
		purego.RegisterLibFunc(&fnCFRelease, cfLib, "CFRelease")
		iokitReady = true
	})
	return iokitReady
}

func makeCFString(s string) uintptr {
	b := append([]byte(s), 0)
	return fnCFStringCreateUTF8(0, &b[0], cfStringEncodingUTF8)
}

func cfStringToGo(cf uintptr) (string, bool) {
	if cf == 0 || fnCFGetTypeID(cf) != fnCFStringGetTypeID() {
		return "", false
	}
	var buf [512]byte
	if !fnCFStringGetCString(cf, &buf[0], int64(len(buf)), cfStringEncodingUTF8) {
		return "", false
	}
	return cStringBytes(buf[:]), true
}

func cfNumberToFloat64(cf uintptr) (float64, bool) {
	if cf == 0 || fnCFGetTypeID(cf) != fnCFNumberGetTypeID() {
		return 0, false
	}
	var v float64
	if !fnCFNumberGetValue(cf, cfNumberFloat64Type, unsafe.Pointer(&v)) {
		return 0, false
	}
	return v, true
}

func cfNumberToInt64(cf uintptr) (int64, bool) {
	if cf == 0 || fnCFGetTypeID(cf) != fnCFNumberGetTypeID() {
		return 0, false
	}
	var v int64
	if !fnCFNumberGetValue(cf, cfNumberSInt64Type, unsafe.Pointer(&v)) {
		return 0, false
	}
	return v, true
}

func ioEntryProperty(entry uint32, key string) uintptr {
	cfKey := makeCFString(key)
	if cfKey == 0 {
		return 0
	}
	defer fnCFRelease(cfKey)
	return fnIORegCreateProp(entry, cfKey, 0, 0)
}

func cfDictNumber(dict uintptr, key string) (float64, bool) {
	if dict == 0 || fnCFGetTypeID(dict) != fnCFDictGetTypeID() {
		return 0, false
	}
	cfKey := makeCFString(key)
	if cfKey == 0 {
		return 0, false
	}
	defer fnCFRelease(cfKey)
	val := fnCFDictionaryGetVal(dict, cfKey)
	return cfNumberToFloat64(val)
}

func validPercent(v float64) *float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 100 {
		return nil
	}
	out := v
	return &out
}

type GPUMonitor struct{}

func NewGPUMonitor() *GPUMonitor {
	return &GPUMonitor{}
}

func (g *GPUMonitor) Collect() []GpuDevice {
	result := make([]GpuDevice, 0)
	if !initIOKit() {
		return result
	}
	serviceName := append([]byte("IOAccelerator"), 0)
	matching := fnIOServiceMatching(&serviceName[0])
	if matching == 0 {
		return result
	}
	var iter uint32
	if fnIOServiceGetMatch(0, matching, &iter) != 0 || iter == 0 {
		return result
	}
	defer fnIOObjectRelease(iter)

	for len(result) < 8 {
		entry := fnIOIteratorNext(iter)
		if entry == 0 {
			break
		}
		func() {
			defer fnIOObjectRelease(entry)
			var id uint64
			if fnIORegGetID(entry, &id) != 0 {
				return
			}
			var nameBuf [128]byte
			fallback := "Graphics adapter"
			if fnIORegGetName(entry, &nameBuf[0]) == 0 {
				if s := cStringBytes(nameBuf[:]); s != "" {
					fallback = s
				}
			}
			name := fallback
			if modelProp := ioEntryProperty(entry, "model"); modelProp != 0 {
				if s, ok := cfStringToGo(modelProp); ok && s != "" {
					name = s
				}
				fnCFRelease(modelProp)
			}
			isApple := strings.HasPrefix(name, "Apple ")

			var util *float64
			var memUsed *uint64
			if statsProp := ioEntryProperty(entry, "PerformanceStatistics"); statsProp != 0 {
				if v, ok := cfDictNumber(statsProp, "Device Utilization %"); ok {
					util = validPercent(v)
				}
				memKey := "vramUsedBytes"
				if isApple {
					memKey = "In use system memory"
				}
				if v, ok := cfDictNumber(statsProp, memKey); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 {
					u := uint64(v)
					memUsed = &u
				}
				fnCFRelease(statsProp)
			}

			var cores *uint64
			if coresProp := ioEntryProperty(entry, "gpu-core-count"); coresProp != 0 {
				if v, ok := cfNumberToInt64(coresProp); ok && v > 0 {
					u := uint64(v)
					cores = &u
				}
				fnCFRelease(coresProp)
			}

			vendor := "Unknown"
			lower := strings.ToLower(name)
			if isApple {
				vendor = "Apple"
			} else if strings.Contains(lower, "intel") {
				vendor = "Intel"
			} else if strings.Contains(lower, "amd") || strings.Contains(lower, "radeon") {
				vendor = "AMD"
			}
			memKind := "unknown"
			if isApple {
				memKind = "shared"
			}

			result = append(result, GpuDevice{
				ID:           fmt.Sprintf("registry:%x", id),
				Name:         name,
				Vendor:       vendor,
				Utilization:  util,
				MemoryUsed:   memUsed,
				MemoryTotal:  nil,
				MemoryKind:   memKind,
				Temperature:  nil,
				PowerWatts:   nil,
				CoreClockMHz: nil,
				Cores:        cores,
				Source:       "macOS IORegistry driver statistics",
			})
		}()
	}

	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}
