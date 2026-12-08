//go:build windows

package main

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	winKernel32               = syscall.NewLazyDLL("kernel32.dll")
	winPsapi                  = syscall.NewLazyDLL("psapi.dll")
	winIphlpapi               = syscall.NewLazyDLL("iphlpapi.dll")
	winNtdll                  = syscall.NewLazyDLL("ntdll.dll")
	procGetSystemTimes        = winKernel32.NewProc("GetSystemTimes")
	procGlobalMemoryStatusEx  = winKernel32.NewProc("GlobalMemoryStatusEx")
	procGetTickCount64        = winKernel32.NewProc("GetTickCount64")
	procGetLogicalDriveStrsW  = winKernel32.NewProc("GetLogicalDriveStringsW")
	procGetDiskFreeSpaceExW   = winKernel32.NewProc("GetDiskFreeSpaceExW")
	procGetVolumeInformationW = winKernel32.NewProc("GetVolumeInformationW")
	procGetPerformanceInfo    = winPsapi.NewProc("GetPerformanceInfo")
	procGetIfTable            = winIphlpapi.NewProc("GetIfTable")
	procRtlGetVersion         = winNtdll.NewProc("RtlGetVersion")
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

type performanceInfo struct {
	Cb                uint32
	CommitTotal       uintptr
	CommitLimit       uintptr
	CommitPeak        uintptr
	PhysicalTotal     uintptr
	PhysicalAvailable uintptr
	SystemCache       uintptr
	KernelTotal       uintptr
	KernelPaged       uintptr
	KernelNonpaged    uintptr
	PageSize          uintptr
	HandleCount       uint32
	ProcessCount      uint32
	ThreadCount       uint32
}

type mibIfRow struct {
	Name            [256]uint16
	Index           uint32
	Type            uint32
	Mtu             uint32
	Speed           uint32
	PhysAddrLen     uint32
	PhysAddr        [8]byte
	AdminStatus     uint32
	OperStatus      uint32
	LastChange      uint32
	InOctets        uint32
	InUcastPkts     uint32
	InNUcastPkts    uint32
	InDiscards      uint32
	InErrors        uint32
	InUnknownProtos uint32
	OutOctets       uint32
	OutUcastPkts    uint32
	OutNUcastPkts   uint32
	OutDiscards     uint32
	OutErrors       uint32
	OutQLen         uint32
	DescrLen        uint32
	Descr           [256]byte
}

type osVersionInfoW struct {
	OSVersionInfoSize uint32
	MajorVersion      uint32
	MinorVersion      uint32
	BuildNumber       uint32
	PlatformID        uint32
	CSDVersion        [128]uint16
}

type winCPUTimes struct {
	idle   uint64
	kernel uint64
	user   uint64
}

type netCounters struct {
	rx uint64
	tx uint64
}

type SystemMonitor struct {
	mu             sync.Mutex
	prevCPU        *winCPUTimes
	lastNetUpdate  time.Time
	lastInterfaces map[string]netCounters
	netWrapBase    map[string]netCounters
	netLastRaw32   map[string]struct{ rx, tx uint32 }
	identity       *SystemIdentity
}

func NewSystemMonitor() *SystemMonitor {
	m := &SystemMonitor{
		lastNetUpdate:  time.Now(),
		lastInterfaces: make(map[string]netCounters),
		netWrapBase:    make(map[string]netCounters),
		netLastRaw32:   make(map[string]struct{ rx, tx uint32 }),
	}
	if t, ok := readWinSystemTimes(); ok {
		m.prevCPU = &t
	}
	for name, c := range m.readWinNetCountersLocked() {
		m.lastInterfaces[name] = c
	}
	return m
}

func filetimeToUint64(ft syscall.Filetime) uint64 {
	return (uint64(ft.HighDateTime) << 32) | uint64(ft.LowDateTime)
}

func readWinSystemTimes() (winCPUTimes, bool) {
	var idle, kernel, user syscall.Filetime
	r1, _, _ := procGetSystemTimes.Call(
		uintptr(unsafe.Pointer(&idle)),
		uintptr(unsafe.Pointer(&kernel)),
		uintptr(unsafe.Pointer(&user)),
	)
	if r1 == 0 {
		return winCPUTimes{}, false
	}
	return winCPUTimes{
		idle:   filetimeToUint64(idle),
		kernel: filetimeToUint64(kernel),
		user:   filetimeToUint64(user),
	}, true
}

func (m *SystemMonitor) readCPUUsageLocked() []float32 {
	n := runtime.NumCPU()
	if n <= 0 {
		n = 1
	}
	curr, ok := readWinSystemTimes()
	if !ok {
		return make([]float32, n)
	}
	if m.prevCPU == nil {
		m.prevCPU = &curr
		time.Sleep(50 * time.Millisecond)
		next, ok2 := readWinSystemTimes()
		if !ok2 {
			return make([]float32, n)
		}
		curr = next
	}
	dIdle := curr.idle - m.prevCPU.idle
	dKernel := curr.kernel - m.prevCPU.kernel
	dUser := curr.user - m.prevCPU.user
	// GetSystemTimes kernel time includes idle time.
	total := dKernel + dUser
	var pct float32
	if total > 0 && total >= dIdle {
		p := float64(total-dIdle) / float64(total) * 100.0
		if p < 0 {
			p = 0
		} else if p > 100 {
			p = 100
		}
		pct = float32(p)
	}
	m.prevCPU = &curr
	out := make([]float32, n)
	for i := range out {
		out[i] = pct
	}
	return out
}

func readWinMemoryStats() (total, used, free, cached, unallocated, swapTotal, swapUsed uint64) {
	var mem memoryStatusEx
	mem.Length = uint32(unsafe.Sizeof(mem))
	if r1, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&mem))); r1 != 0 {
		total = mem.TotalPhys
		free = mem.AvailPhys
		unallocated = mem.AvailPhys
		if total >= free {
			used = total - free
		}
		if mem.TotalPageFile > total {
			swapTotal = mem.TotalPageFile - total
		}
		if mem.TotalPageFile >= mem.AvailPageFile {
			commitUsed := mem.TotalPageFile - mem.AvailPageFile
			if commitUsed > used {
				swapUsed = commitUsed - used
				if swapUsed > swapTotal {
					swapUsed = swapTotal
				}
			}
		}
	}
	var pi performanceInfo
	pi.Cb = uint32(unsafe.Sizeof(pi))
	if r1, _, _ := procGetPerformanceInfo.Call(uintptr(unsafe.Pointer(&pi)), uintptr(pi.Cb)); r1 != 0 {
		cached = uint64(pi.SystemCache) * uint64(pi.PageSize)
	}
	return
}

func readWinUptime() uint64 {
	r1, _, _ := procGetTickCount64.Call()
	return uint64(r1) / 1000
}

func readRegString(root syscall.Handle, subkey, valueName string) string {
	subPtr, err := syscall.UTF16PtrFromString(subkey)
	if err != nil {
		return ""
	}
	var hKey syscall.Handle
	if syscall.RegOpenKeyEx(root, subPtr, 0, syscall.KEY_READ, &hKey) != nil {
		return ""
	}
	defer syscall.RegCloseKey(hKey)

	valPtr, err := syscall.UTF16PtrFromString(valueName)
	if err != nil {
		return ""
	}
	var typ uint32
	var buf [512]byte
	sz := uint32(len(buf))
	if syscall.RegQueryValueEx(hKey, valPtr, nil, &typ, &buf[0], &sz) != nil || sz < 2 {
		return ""
	}
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[0])), int(sz)/2)
	return strings.TrimSpace(syscall.UTF16ToString(u16))
}

func readWinIdentity() SystemIdentity {
	var cpuModel *string
	if s := readRegString(syscall.HKEY_LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, "ProcessorNameString"); s != "" {
		cpuModel = &s
	}
	n := runtime.NumCPU()
	var physCores *int
	if n > 0 {
		physCores = &n
	}

	var osVer, kernVer *string
	var vi osVersionInfoW
	vi.OSVersionInfoSize = uint32(unsafe.Sizeof(vi))
	if r1, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&vi))); r1 == 0 {
		osStr := fmt.Sprintf("Windows %d.%d (Build %d)", vi.MajorVersion, vi.MinorVersion, vi.BuildNumber)
		kernStr := fmt.Sprintf("%d.%d.%d", vi.MajorVersion, vi.MinorVersion, vi.BuildNumber)
		osVer = &osStr
		kernVer = &kernStr
	}

	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x86_64"
	} else if arch == "arm64" {
		arch = "aarch64"
	}

	return SystemIdentity{
		CPUModel:      cpuModel,
		PhysicalCores: physCores,
		Architecture:  arch,
		Platform:      "windows",
		OSVersion:     osVer,
		KernelVersion: kernVer,
	}
}

func readWinVolumes() ([]VolumeDetails, uint64, uint64, uint64) {
	var buf [512]uint16
	r1, _, _ := procGetLogicalDriveStrsW.Call(uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if r1 == 0 {
		return []VolumeDetails{}, 0, 0, 0
	}

	sysDrive := strings.ToUpper(strings.TrimSpace(readRegString(
		syscall.HKEY_LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows NT\CurrentVersion`,
		"SystemRoot",
	)))
	sysLetter := "C:\\"
	if len(sysDrive) >= 2 && sysDrive[1] == ':' {
		sysLetter = sysDrive[:2] + `\`
	}

	vols := make([]VolumeDetails, 0)
	var rootTotal, rootUsed, rootFree uint64

	pos := 0
	for pos < len(buf) && buf[pos] != 0 {
		end := pos
		for end < len(buf) && buf[end] != 0 {
			end++
		}
		drive := syscall.UTF16ToString(buf[pos:end])
		pos = end + 1

		drivePtr, err := syscall.UTF16PtrFromString(drive)
		if err != nil {
			continue
		}
		var avail, total, freeBytes uint64
		ok, _, _ := procGetDiskFreeSpaceExW.Call(
			uintptr(unsafe.Pointer(drivePtr)),
			uintptr(unsafe.Pointer(&avail)),
			uintptr(unsafe.Pointer(&total)),
			uintptr(unsafe.Pointer(&freeBytes)),
		)
		if ok == 0 || total == 0 {
			continue
		}

		var volName [256]uint16
		var fsName [64]uint16
		var flags uint32
		_, _, _ = procGetVolumeInformationW.Call(
			uintptr(unsafe.Pointer(drivePtr)),
			uintptr(unsafe.Pointer(&volName[0])),
			uintptr(len(volName)),
			0,
			0,
			uintptr(unsafe.Pointer(&flags)),
			uintptr(unsafe.Pointer(&fsName[0])),
			uintptr(len(fsName)),
		)
		name := syscall.UTF16ToString(volName[:])
		if name == "" {
			name = strings.TrimSuffix(drive, `\`)
		}
		fs := syscall.UTF16ToString(fsName[:])
		const fileReadOnlyVolume = 0x00080000
		vols = append(vols, VolumeDetails{
			Name:       name,
			Mount:      drive,
			FileSystem: fs,
			Total:      total,
			Available:  avail,
			ReadOnly:   (flags & fileReadOnlyVolume) != 0,
		})
		if strings.EqualFold(drive, sysLetter) || rootTotal == 0 {
			if strings.EqualFold(drive, sysLetter) {
				rootTotal = total
				rootFree = avail
				if total >= avail {
					rootUsed = total - avail
				}
			}
		}
	}
	sort.Slice(vols, func(i, j int) bool { return vols[i].Mount < vols[j].Mount })
	return vols, rootTotal, rootUsed, rootFree
}

func (m *SystemMonitor) readWinNetCountersLocked() map[string]netCounters {
	res := make(map[string]netCounters)
	var size uint32
	_, _, _ = procGetIfTable.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if size < 4 {
		return res
	}
	buf := make([]byte, uintptr(size)+unsafe.Sizeof(mibIfRow{}))
	r1, _, _ := procGetIfTable.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0)
	if r1 != 0 {
		return res
	}
	numEntries := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := unsafe.Sizeof(mibIfRow{})
	offset := uintptr(4)
	for i := uint32(0); i < numEntries; i++ {
		if offset+rowSize > uintptr(len(buf)) {
			break
		}
		row := (*mibIfRow)(unsafe.Pointer(&buf[offset]))
		offset += rowSize
		name := strings.TrimSpace(string(row.Descr[:row.DescrLen]))
		name = strings.TrimRight(name, "\x00 ")
		if name == "" {
			name = fmt.Sprintf("if%d", row.Index)
		}
		rx32 := row.InOctets
		tx32 := row.OutOctets
		base := m.netWrapBase[name]
		prev, hasPrev := m.netLastRaw32[name]
		if hasPrev {
			if rx32 < prev.rx {
				base.rx += 1 << 32
			}
			if tx32 < prev.tx {
				base.tx += 1 << 32
			}
		}
		m.netWrapBase[name] = base
		m.netLastRaw32[name] = struct{ rx, tx uint32 }{rx: rx32, tx: tx32}
		res[name] = netCounters{
			rx: base.rx + uint64(rx32),
			tx: base.tx + uint64(tx32),
		}
	}
	return res
}

func calcNetRate(curr, prev uint64, elapsed float64) *uint64 {
	if elapsed <= 0 || math.IsNaN(elapsed) || math.IsInf(elapsed, 0) || curr < prev {
		return nil
	}
	rate := uint64(float64(curr-prev) / elapsed)
	return &rate
}

func (m *SystemMonitor) calculateNetworkStatsLocked() (*uint64, *uint64, []InterfaceDetails) {
	now := time.Now()
	elapsed := now.Sub(m.lastNetUpdate).Seconds()
	current := m.readWinNetCountersLocked()

	names := make([]string, 0, len(current))
	for name := range current {
		names = append(names, name)
	}
	sort.Strings(names)

	interfaces := make([]InterfaceDetails, 0, len(names))
	var rxTotal, txTotal uint64
	rxValid := len(names) > 0
	txValid := len(names) > 0

	for _, name := range names {
		tot := current[name]
		var rxRate, txRate *uint64
		if prev, ok := m.lastInterfaces[name]; ok {
			rxRate = calcNetRate(tot.rx, prev.rx, elapsed)
			txRate = calcNetRate(tot.tx, prev.tx, elapsed)
		}
		if rxRate == nil {
			rxValid = false
		} else {
			rxTotal += *rxRate
		}
		if txRate == nil {
			txValid = false
		} else {
			txTotal += *txRate
		}
		interfaces = append(interfaces, InterfaceDetails{
			Name:          name,
			Received:      rxRate,
			Sent:          txRate,
			ReceivedTotal: tot.rx,
			SentTotal:     tot.tx,
		})
	}

	m.lastNetUpdate = now
	m.lastInterfaces = current

	var rxOut, txOut *uint64
	if rxValid {
		v := rxTotal
		rxOut = &v
	}
	if txValid {
		v := txTotal
		txOut = &v
	}
	return rxOut, txOut, interfaces
}

func (m *SystemMonitor) CollectStats() SystemStats {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.identity == nil {
		id := readWinIdentity()
		m.identity = &id
	}
	cpuUsage := m.readCPUUsageLocked()
	memTotal, memUsed, memFree, memCached, memUnalloc, swapTotal, swapUsed := readWinMemoryStats()
	vols, diskTotal, diskUsed, diskFree := readWinVolumes()
	netRx, netTx, ifaces := m.calculateNetworkStatsLocked()

	return SystemStats{
		Details: ResourceDetails{
			Identity:          *m.identity,
			MemoryUnallocated: memUnalloc,
			SwapTotal:         swapTotal,
			SwapUsed:          swapUsed,
			Volumes:           vols,
			Interfaces:        ifaces,
		},
		CPUUsage:       cpuUsage,
		MemoryTotal:    memTotal,
		MemoryUsed:     memUsed,
		MemoryFree:     memFree,
		MemoryCached:   memCached,
		Uptime:         readWinUptime(),
		LoadAvg:        [3]float64{0, 0, 0},
		NetworkRxBytes: netRx,
		NetworkTxBytes: netTx,
		DiskTotalBytes: diskTotal,
		DiskUsedBytes:  diskUsed,
		DiskFreeBytes:  diskFree,
	}
}
