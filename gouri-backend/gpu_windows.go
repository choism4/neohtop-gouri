//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

type GPUMonitor struct{}

func NewGPUMonitor() *GPUMonitor {
	return &GPUMonitor{}
}

func readRegQwordOrDword(root syscall.Handle, subkey, valueName string) *uint64 {
	subPtr, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return nil
	}
	var hKey syscall.Handle
	if syscall.RegOpenKeyEx(root, subPtr, 0, syscall.KEY_READ, &hKey) != nil {
		return nil
	}
	defer syscall.RegCloseKey(hKey)

	valPtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return nil
	}
	var typ uint32
	var buf [8]byte
	sz := uint32(len(buf))
	if syscall.RegQueryValueEx(hKey, valPtr, nil, &typ, &buf[0], &sz) != nil {
		return nil
	}
	if sz == 8 {
		v := binary.LittleEndian.Uint64(buf[:8])
		return &v
	}
	if sz == 4 {
		v := uint64(binary.LittleEndian.Uint32(buf[:4]))
		return &v
	}
	return nil
}

func (g *GPUMonitor) Collect() []GpuDevice {
	const classKey = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`
	rootPtr, err := syscall.UTF16PtrFromString(classKey)
	if err != nil {
		return []GpuDevice{}
	}
	var hClass syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, rootPtr, 0, syscall.KEY_READ, &hClass) != nil {
		return []GpuDevice{}
	}
	defer syscall.RegCloseKey(hClass)

	result := make([]GpuDevice, 0)
	for idx := uint32(0); idx < 16; idx++ {
		var nameBuf [128]uint16
		nameLen := uint32(len(nameBuf))
		if syscall.RegEnumKeyEx(hClass, idx, &nameBuf[0], &nameLen, nil, nil, nil, nil) != nil {
			break
		}
		subName := syscall.UTF16ToString(nameBuf[:nameLen])
		if subName == "" || subName == "Properties" {
			continue
		}
		fullSub := classKey + `\` + subName
		desc := readRegString(syscall.HKEY_LOCAL_MACHINE, fullSub, "DriverDesc")
		if desc == "" {
			continue
		}
		lower := strings.ToLower(desc)
		vendor := "Unknown"
		switch {
		case strings.Contains(lower, "nvidia"):
			vendor = "NVIDIA"
		case strings.Contains(lower, "amd"), strings.Contains(lower, "radeon"):
			vendor = "AMD"
		case strings.Contains(lower, "intel"):
			vendor = "Intel"
		case strings.Contains(lower, "microsoft"):
			vendor = "Microsoft"
		}
		vram := readRegQwordOrDword(syscall.HKEY_LOCAL_MACHINE, fullSub, "HardwareInformation.qwMemorySize")
		if vram == nil {
			vram = readRegQwordOrDword(syscall.HKEY_LOCAL_MACHINE, fullSub, "HardwareInformation.MemorySize")
		}
		memKind := "unknown"
		if vram != nil && *vram > 0 {
			memKind = "dedicated"
		}
		result = append(result, GpuDevice{
			ID:          fmt.Sprintf("win:%s", subName),
			Name:        desc,
			Vendor:      vendor,
			MemoryTotal: vram,
			MemoryKind:  memKind,
			Source:      "Windows Display Driver Registry",
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	_ = unsafe.Sizeof(0)
	return result
}
