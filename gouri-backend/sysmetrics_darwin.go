//go:build darwin

package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	hostVMInfo64         = 4
	hostVMInfo64Count    = 40
	processorCPULoadInfo = 2
	cpuStateMax          = 4
	afLink               = 18
	mntNowait            = 2
	mntReadOnly          = 0x00000001
	mntDontBrowse        = 0x00100000
)

// Typed C ABI structs verified against macOS SDK (<mach/vm_statistics.h>, <sys/sysctl.h>, <ifaddrs.h>, <net/if.h>).
type darwinVMStatistics64 struct {
	FreeCount            uint32
	ActiveCount          uint32
	InactiveCount        uint32
	WireCount            uint32
	ZeroFillCount        uint64
	Reactivations        uint64
	Pageins              uint64
	Pageouts             uint64
	Faults               uint64
	CowFaults            uint64
	Lookups              uint64
	Hits                 uint64
	Pagesizes            uint64
	Purges               uint64
	PurgeableCount       uint32
	SpeculativeCount     uint32
	Decompressions       uint64
	Compressions         uint64
	Swapins              uint64
	Swapouts             uint64
	CompressorPageCount  uint32
	ThrottledCount       uint32
	ExternalPageCount    uint32
	InternalPageCount    uint32
	TotalUncompressedPgs uint64
}

type darwinXswUsage struct {
	Total     uint64
	Avail     uint64
	Used      uint64
	Pagesize  int32
	Encrypted bool
	_         [3]byte
}

type darwinLoadAvg struct {
	LdAvg  [3]uint32
	_      uint32
	FScale int64
}

type darwinIfAddrs struct {
	Next      *darwinIfAddrs
	Name      *byte
	Flags     uint32
	_         uint32
	Addr      *darwinSockAddr
	Netmask   unsafe.Pointer
	DstAddr   unsafe.Pointer
	Data      *darwinIfData
}

type darwinSockAddr struct {
	Len    byte
	Family byte
}

type darwinIfData struct {
	_      [40]byte
	IBytes uint32
	OBytes uint32
}

var (
	sysLibOnce         sync.Once
	fnMachHostSelf     func() uint32
	fnTaskSelfTrap     func() uint32
	fnHostStatistics64 func(host uint32, flavor int32, info unsafe.Pointer, count *uint32) int32
	fnHostProcInfo     func(host uint32, flavor int32, outProcCount *uint32, outInfo *unsafe.Pointer, outInfoCnt *uint32) int32
	fnVMDeallocate     func(targetTask uint32, address unsafe.Pointer, size uintptr) int32
	fnGetIfAddrs       func(ifap **darwinIfAddrs) int32
	fnFreeIfAddrs      func(ifa *darwinIfAddrs)
	fnSysctlByName     func(name *byte, oldp unsafe.Pointer, oldlenp *uintptr, newp unsafe.Pointer, newlen uintptr) int32
)

func initSysLib() {
	sysLibOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&fnMachHostSelf, lib, "mach_host_self")
		purego.RegisterLibFunc(&fnTaskSelfTrap, lib, "task_self_trap")
		purego.RegisterLibFunc(&fnHostStatistics64, lib, "host_statistics64")
		purego.RegisterLibFunc(&fnHostProcInfo, lib, "host_processor_info")
		purego.RegisterLibFunc(&fnVMDeallocate, lib, "vm_deallocate")
		purego.RegisterLibFunc(&fnGetIfAddrs, lib, "getifaddrs")
		purego.RegisterLibFunc(&fnFreeIfAddrs, lib, "freeifaddrs")
		purego.RegisterLibFunc(&fnSysctlByName, lib, "sysctlbyname")
	})
}

func sysctlRaw(name string) ([]byte, error) {
	initSysLib()
	if fnSysctlByName == nil {
		return nil, fmt.Errorf("sysctlbyname unavailable")
	}
	cName := append([]byte(name), 0)
	var size uintptr
	if fnSysctlByName(&cName[0], nil, &size, nil, 0) != 0 || size == 0 {
		return nil, fmt.Errorf("sysctlbyname(%s) size failed", name)
	}
	buf := make([]byte, size)
	if fnSysctlByName(&cName[0], unsafe.Pointer(&buf[0]), &size, nil, 0) != 0 {
		return nil, fmt.Errorf("sysctlbyname(%s) read failed", name)
	}
	return buf[:size], nil
}

func sysctlUint64(name string) (uint64, error) {
	raw, err := sysctlRaw(name)
	if err != nil || len(raw) < 8 {
		return 0, fmt.Errorf("sysctlUint64(%s): %v", name, err)
	}
	return binary.LittleEndian.Uint64(raw[:8]), nil
}

type cpuCoreTicks struct {
	user   uint32
	system uint32
	idle   uint32
	nice   uint32
}

type netCounters struct {
	rx uint64
	tx uint64
}

type SystemMonitor struct {
	mu             sync.Mutex
	prevCPUTicks   []cpuCoreTicks
	lastNetUpdate  time.Time
	lastInterfaces map[string]netCounters
	netWrapBase    map[string]netCounters
	netLastRaw32   map[string]struct{ rx, tx uint32 }
	identity       *SystemIdentity
}

func NewSystemMonitor() *SystemMonitor {
	initSysLib()
	m := &SystemMonitor{
		lastNetUpdate:  time.Now(),
		lastInterfaces: make(map[string]netCounters),
		netWrapBase:    make(map[string]netCounters),
		netLastRaw32:   make(map[string]struct{ rx, tx uint32 }),
	}
	m.prevCPUTicks = readCPUTicks()
	for name, c := range m.readNetworkCountersLocked() {
		m.lastInterfaces[name] = c
	}
	return m
}

func readCPUTicks() []cpuCoreTicks {
	initSysLib()
	if fnMachHostSelf == nil || fnHostProcInfo == nil || fnVMDeallocate == nil {
		return nil
	}
	host := fnMachHostSelf()
	var numCPUs uint32
	var infoPtr unsafe.Pointer
	var infoCnt uint32
	kr := fnHostProcInfo(host, processorCPULoadInfo, &numCPUs, &infoPtr, &infoCnt)
	if kr != 0 || infoPtr == nil || numCPUs == 0 {
		return nil
	}
	defer func() {
		if fnTaskSelfTrap != nil {
			fnVMDeallocate(fnTaskSelfTrap(), infoPtr, uintptr(infoCnt)*4)
		}
	}()

	ticks := make([]cpuCoreTicks, numCPUs)
	raw := unsafe.Slice((*uint32)(infoPtr), int(numCPUs)*cpuStateMax)
	for i := 0; i < int(numCPUs); i++ {
		base := i * cpuStateMax
		ticks[i] = cpuCoreTicks{
			user:   raw[base+0],
			system: raw[base+1],
			idle:   raw[base+2],
			nice:   raw[base+3],
		}
	}
	return ticks
}

func (m *SystemMonitor) readCPUUsageLocked() []float32 {
	curr := readCPUTicks()
	if len(curr) == 0 {
		n := runtime.NumCPU()
		if n <= 0 {
			n = 1
		}
		return make([]float32, n)
	}
	if len(m.prevCPUTicks) != len(curr) {
		m.prevCPUTicks = curr
		time.Sleep(50 * time.Millisecond)
		curr = readCPUTicks()
		if len(curr) != len(m.prevCPUTicks) {
			return make([]float32, len(m.prevCPUTicks))
		}
	}

	out := make([]float32, len(curr))
	for i := range curr {
		dUser := uint64(curr[i].user - m.prevCPUTicks[i].user)
		dSys := uint64(curr[i].system - m.prevCPUTicks[i].system)
		dIdle := uint64(curr[i].idle - m.prevCPUTicks[i].idle)
		dNice := uint64(curr[i].nice - m.prevCPUTicks[i].nice)
		total := dUser + dSys + dIdle + dNice
		if total > 0 {
			pct := float64(dUser+dSys+dNice) / float64(total) * 100.0
			if pct < 0 {
				pct = 0
			} else if pct > 100 {
				pct = 100
			}
			out[i] = float32(pct)
		}
	}
	m.prevCPUTicks = curr
	return out
}

func readMemoryStats() (total, used, free, cached, unallocated uint64) {
	initSysLib()
	total, _ = sysctlUint64("hw.memsize")
	pageSize := uint64(syscall.Getpagesize())
	if pageSize == 0 {
		pageSize = 16384
	}
	if fnMachHostSelf == nil || fnHostStatistics64 == nil {
		return total, 0, total, 0, total
	}
	var vm darwinVMStatistics64
	count := uint32(hostVMInfo64Count)
	kr := fnHostStatistics64(fnMachHostSelf(), hostVMInfo64, unsafe.Pointer(&vm), &count)
	if kr != 0 {
		return total, 0, total, 0, total
	}
	freePages := uint64(vm.FreeCount)
	activePages := uint64(vm.ActiveCount)
	wirePages := uint64(vm.WireCount)
	purgeablePages := uint64(vm.PurgeableCount)
	speculativePages := uint64(vm.SpeculativeCount)
	compressorPages := uint64(vm.CompressorPageCount)
	externalPages := uint64(vm.ExternalPageCount)
	internalPages := uint64(vm.InternalPageCount)

	var appPages uint64
	if internalPages > purgeablePages {
		appPages = internalPages - purgeablePages
	}
	used = (appPages + wirePages + compressorPages) * pageSize
	if used == 0 && (activePages+wirePages) > 0 {
		used = (activePages + wirePages + compressorPages) * pageSize
	}
	if total > 0 && used > total {
		used = total
	}
	if total >= used {
		free = total - used
	}
	cached = externalPages * pageSize
	if freePages > speculativePages {
		unallocated = (freePages - speculativePages) * pageSize
	} else {
		unallocated = freePages * pageSize
	}
	return total, used, free, cached, unallocated
}

func readSwapUsage() (total, used uint64) {
	raw, err := sysctlRaw("vm.swapusage")
	if err != nil || len(raw) < int(unsafe.Sizeof(darwinXswUsage{})) {
		return 0, 0
	}
	sw := (*darwinXswUsage)(unsafe.Pointer(&raw[0]))
	return sw.Total, sw.Used
}

func readLoadAvg() [3]float64 {
	raw, err := sysctlRaw("vm.loadavg")
	if err != nil || len(raw) < int(unsafe.Sizeof(darwinLoadAvg{})) {
		return [3]float64{0, 0, 0}
	}
	la := (*darwinLoadAvg)(unsafe.Pointer(&raw[0]))
	fscale := float64(la.FScale)
	if fscale <= 0 {
		fscale = 2048.0
	}
	return [3]float64{
		float64(la.LdAvg[0]) / fscale,
		float64(la.LdAvg[1]) / fscale,
		float64(la.LdAvg[2]) / fscale,
	}
}

func readUptime() uint64 {
	raw, err := sysctlRaw("kern.boottime")
	if err != nil || len(raw) < 8 {
		return 0
	}
	bootSec := int64(binary.LittleEndian.Uint64(raw[0:8]))
	nowSec := time.Now().Unix()
	if nowSec > bootSec && bootSec > 0 {
		return uint64(nowSec - bootSec)
	}
	return 0
}

func readIdentity() SystemIdentity {
	var cpuModel *string
	if brand, err := syscall.Sysctl("machdep.cpu.brand_string"); err == nil {
		brand = strings.TrimSpace(brand)
		if brand != "" {
			cpuModel = &brand
		}
	}
	var physCores *int
	if n, err := syscall.SysctlUint32("hw.physicalcpu"); err == nil && n > 0 {
		v := int(n)
		physCores = &v
	}
	var osVer *string
	if prod, err := syscall.Sysctl("kern.osproductversion"); err == nil && strings.TrimSpace(prod) != "" {
		v := "macOS " + strings.TrimSpace(prod)
		osVer = &v
	}
	var kernVer *string
	if rel, err := syscall.Sysctl("kern.osrelease"); err == nil && strings.TrimSpace(rel) != "" {
		v := strings.TrimSpace(rel)
		kernVer = &v
	}
	arch := runtime.GOARCH
	if arch == "arm64" {
		arch = "aarch64"
	} else if arch == "amd64" {
		arch = "x86_64"
	}
	return SystemIdentity{
		CPUModel:      cpuModel,
		PhysicalCores: physCores,
		Architecture:  arch,
		Platform:      "macos",
		OSVersion:     osVer,
		KernelVersion: kernVer,
	}
}

func cStringFromInt8(buf []int8) string {
	b := make([]byte, 0, len(buf))
	for _, c := range buf {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b)
}

func readVolumes() ([]VolumeDetails, uint64, uint64, uint64) {
	n, err := syscall.Getfsstat(nil, mntNowait)
	if err != nil || n <= 0 {
		return []VolumeDetails{}, 0, 0, 0
	}
	stats := make([]syscall.Statfs_t, n+4)
	n, err = syscall.Getfsstat(stats, mntNowait)
	if err != nil || n <= 0 {
		return []VolumeDetails{}, 0, 0, 0
	}
	vols := make([]VolumeDetails, 0, n)
	var rootTotal, rootUsed, rootFree uint64
	for i := 0; i < n; i++ {
		st := stats[i]
		mount := cStringFromInt8(st.Mntonname[:])
		fsType := cStringFromInt8(st.Fstypename[:])
		devName := cStringFromInt8(st.Mntfromname[:])
		if mount == "" {
			continue
		}
		if st.Flags&mntDontBrowse != 0 && mount != "/" {
			continue
		}
		if fsType == "devfs" || fsType == "autofs" || fsType == "nullfs" {
			continue
		}
		bsize := uint64(st.Bsize)
		total := st.Blocks * bsize
		avail := st.Bavail * bsize
		if total == 0 {
			continue
		}
		vols = append(vols, VolumeDetails{
			Name:       devName,
			Mount:      mount,
			FileSystem: fsType,
			Total:      total,
			Available:  avail,
			ReadOnly:   (st.Flags & mntReadOnly) != 0,
		})
		if mount == "/" {
			rootTotal += total
			if total >= avail {
				rootUsed += total - avail
			}
			rootFree += avail
		}
	}
	sort.Slice(vols, func(i, j int) bool { return vols[i].Mount < vols[j].Mount })
	return vols, rootTotal, rootUsed, rootFree
}

func readCStringPtr(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	var out []byte
	for i := uintptr(0); i < 256; i++ {
		b := *(*byte)(unsafe.Add(unsafe.Pointer(ptr), i))
		if b == 0 {
			break
		}
		out = append(out, b)
	}
	return string(out)
}

func (m *SystemMonitor) readNetworkCountersLocked() map[string]netCounters {
	initSysLib()
	res := make(map[string]netCounters)
	if fnGetIfAddrs == nil || fnFreeIfAddrs == nil {
		return res
	}
	var head *darwinIfAddrs
	if fnGetIfAddrs(&head) != 0 || head == nil {
		return res
	}
	defer fnFreeIfAddrs(head)

	for cur := head; cur != nil; cur = cur.Next {
		if cur.Addr != nil && cur.Data != nil && cur.Addr.Family == afLink {
			name := readCStringPtr(cur.Name)
			if name != "" {
				rx32 := cur.Data.IBytes
				tx32 := cur.Data.OBytes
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
	current := m.readNetworkCountersLocked()

	names := make([]string, 0, len(current))
	for name := range current {
		names = append(names, name)
	}
	sort.Strings(names)

	interfaces := make([]InterfaceDetails, 0, len(names))
	var rxTotal uint64
	var txTotal uint64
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
		id := readIdentity()
		m.identity = &id
	}
	cpuUsage := m.readCPUUsageLocked()
	memTotal, memUsed, memFree, memCached, memUnalloc := readMemoryStats()
	swapTotal, swapUsed := readSwapUsage()
	vols, diskTotal, diskUsed, diskFree := readVolumes()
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
		Uptime:         readUptime(),
		LoadAvg:        readLoadAvg(),
		NetworkRxBytes: netRx,
		NetworkTxBytes: netTx,
		DiskTotalBytes: diskTotal,
		DiskUsedBytes:  diskUsed,
		DiskFreeBytes:  diskFree,
	}
}
