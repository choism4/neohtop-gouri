//go:build linux

package main

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type GPUMonitor struct{}

func NewGPUMonitor() *GPUMonitor {
	return &GPUMonitor{}
}

func readTrimmedFile(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readSysfsUint64(path string) *uint64 {
	s := readTrimmedFile(path)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		return nil
	}
	return &v
}

func readSysfsFloat64(path string) *float64 {
	s := readTrimmedFile(path)
	if s == "" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	return &v
}

func (g *GPUMonitor) Collect() []GpuDevice {
	cards, err := filepath.Glob("/sys/class/drm/card[0-9]*/device")
	if err != nil || len(cards) == 0 {
		return []GpuDevice{}
	}
	sort.Strings(cards)

	result := make([]GpuDevice, 0, len(cards))
	for _, devDir := range cards {
		vendorHex := strings.ToLower(readTrimmedFile(filepath.Join(devDir, "vendor")))
		deviceHex := strings.ToLower(readTrimmedFile(filepath.Join(devDir, "device")))
		if vendorHex == "" && deviceHex == "" {
			continue
		}
		vendor := "Unknown"
		switch vendorHex {
		case "0x1002":
			vendor = "AMD"
		case "0x10de":
			vendor = "NVIDIA"
		case "0x8086":
			vendor = "Intel"
		}
		cardName := filepath.Base(filepath.Dir(devDir))
		name := vendor + " GPU " + strings.TrimPrefix(deviceHex, "0x")
		if vendor == "Unknown" {
			name = "Graphics adapter (" + cardName + ")"
		}

		var util *float64
		if u := readSysfsFloat64(filepath.Join(devDir, "gpu_busy_percent")); u != nil && *u >= 0 && *u <= 100 {
			util = u
		}
		memUsed := readSysfsUint64(filepath.Join(devDir, "mem_info_vram_used"))
		memTotal := readSysfsUint64(filepath.Join(devDir, "mem_info_vram_total"))
		memKind := "unknown"
		if memTotal != nil && *memTotal > 0 {
			memKind = "dedicated"
		}

		var temp *float64
		if hwmons, err := filepath.Glob(filepath.Join(devDir, "hwmon", "hwmon*", "temp1_input")); err == nil && len(hwmons) > 0 {
			if milli := readSysfsFloat64(hwmons[0]); milli != nil {
				c := *milli / 1000.0
				temp = &c
			}
		}

		result = append(result, GpuDevice{
			ID:          "drm:" + cardName,
			Name:        name,
			Vendor:      vendor,
			Utilization: util,
			MemoryUsed:  memUsed,
			MemoryTotal: memTotal,
			MemoryKind:  memKind,
			Temperature: temp,
			Source:      "Linux sysfs DRM",
		})
	}
	return result
}
