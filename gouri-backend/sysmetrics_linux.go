//go:build linux

package main

import (
	"bufio"
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type linuxCPUTicks struct {
	active uint64
	total  uint64
}

type netCounters struct {
	rx uint64
	tx uint64
}

type SystemMonitor struct {
	mu             sync.Mutex
	prevCPUTicks   []linuxCPUTicks
	lastNetUpdate  time.Time
	lastInterfaces map[string]netCounters
	identity       *SystemIdentity
}

func NewSystemMonitor() *SystemMonitor {
	m := &SystemMonitor{
		lastNetUpdate:  time.Now(),
		lastInterfaces: make(map[string]netCounters),
	}
	m.prevCPUTicks = readLinuxCPUTicks()
	for name, c := range readLinuxNetCounters() {
		m.lastInterfaces[name] = c
	}
	return m
}

func readLinuxCPUTicks() []linuxCPUTicks {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return nil
	}
	defer f.Close()

	var ticks []linuxCPUTicks
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "cpu") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] == "cpu" {
			continue
		}
		var vals [10]uint64
		n := len(fields) - 1
		if n > len(vals) {
			n = len(vals)
		}
		for i := 0; i < n; i++ {
			vals[i], _ = strconv.ParseUint(fields[i+1], 10, 64)
		}
		idle := vals[3] + vals[4] // idle + iowait
		var total uint64
		for i := 0; i < n; i++ {
			total += vals[i]
		}
		active := uint64(0)
		if total > idle {
			active = total - idle
		}
		ticks = append(ticks, linuxCPUTicks{active: active, total: total})
	}
	return ticks
}

func (m *SystemMonitor) readCPUUsageLocked() []float32 {
	curr := readLinuxCPUTicks()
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
		curr = readLinuxCPUTicks()
		if len(curr) != len(m.prevCPUTicks) {
			return make([]float32, len(m.prevCPUTicks))
		}
	}
	out := make([]float32, len(curr))
	for i := range curr {
		dTotal := curr[i].total - m.prevCPUTicks[i].total
		dActive := curr[i].active - m.prevCPUTicks[i].active
		if dTotal > 0 {
			pct := float64(dActive) / float64(dTotal) * 100.0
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

func readLinuxMemoryStats() (total, used, free, cached, unallocated, swapTotal, swapUsed uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return
	}
	defer f.Close()

	vals := make(map[string]uint64)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		key := strings.TrimSpace(line[:colon])
		fields := strings.Fields(line[colon+1:])
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseUint(fields[0], 10, 64)
		if err != nil {
			continue
		}
		if len(fields) >= 2 && strings.EqualFold(fields[1], "kB") {
			v *= 1024
		}
		vals[key] = v
	}

	total = vals["MemTotal"]
	free = vals["MemFree"]
	cached = vals["Cached"] + vals["SReclaimable"]
	avail, hasAvail := vals["MemAvailable"]
	if hasAvail {
		unallocated = avail
		if total >= avail {
			used = total - avail
		}
	} else {
		buffers := vals["Buffers"]
		nonAvail := free + buffers + cached
		if total >= nonAvail {
			used = total - nonAvail
		}
		unallocated = free
	}
	swapTotal = vals["SwapTotal"]
	swapFree := vals["SwapFree"]
	if swapTotal >= swapFree {
		swapUsed = swapTotal - swapFree
	}
	return
}

func readLinuxLoadAvg() [3]float64 {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return [3]float64{}
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 3 {
		return [3]float64{}
	}
	var out [3]float64
	for i := 0; i < 3; i++ {
		out[i], _ = strconv.ParseFloat(fields[i], 64)
	}
	return out
}

func readLinuxUptime() uint64 {
	raw, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v < 0 {
		return 0
	}
	return uint64(v)
}

func readLinuxIdentity() SystemIdentity {
	var cpuModel *string
	coreIDs := make(map[string]struct{})
	var curPhys string

	if f, err := os.Open("/proc/cpuinfo"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := sc.Text()
			colon := strings.IndexByte(line, ':')
			if colon < 0 {
				continue
			}
			k := strings.TrimSpace(line[:colon])
			v := strings.TrimSpace(line[colon+1:])
			switch k {
			case "model name", "Hardware", "Processor":
				if cpuModel == nil && v != "" {
					cp := v
					cpuModel = &cp
				}
			case "physical id":
				curPhys = v
			case "core id":
				coreIDs[curPhys+":"+v] = struct{}{}
			}
		}
	}

	var physCores *int
	if len(coreIDs) > 0 {
		n := len(coreIDs)
		physCores = &n
	} else if n := runtime.NumCPU(); n > 0 {
		physCores = &n
	}

	var osVer *string
	if raw, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				v := strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\"'")
				if v != "" {
					osVer = &v
				}
				break
			}
		}
	}

	var kernVer *string
	var uts syscall.Utsname
	if syscall.Uname(&uts) == nil {
		b := make([]byte, 0, len(uts.Release))
		for _, c := range uts.Release {
			if c == 0 {
				break
			}
			b = append(b, byte(c))
		}
		if s := strings.TrimSpace(string(b)); s != "" {
			kernVer = &s
		}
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
		Platform:      "linux",
		OSVersion:     osVer,
		KernelVersion: kernVer,
	}
}

func unescapeMountField(s string) string {
	s = strings.ReplaceAll(s, `\040`, " ")
	s = strings.ReplaceAll(s, `\011`, "\t")
	s = strings.ReplaceAll(s, `\012`, "\n")
	s = strings.ReplaceAll(s, `\134`, `\`)
	return s
}

func readLinuxVolumes() ([]VolumeDetails, uint64, uint64, uint64) {
	f, err := os.Open("/proc/self/mounts")
	if err != nil {
		return []VolumeDetails{}, 0, 0, 0
	}
	defer f.Close()

	pseudoFS := map[string]bool{
		"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true,
		"tmpfs": true, "cgroup": true, "cgroup2": true, "pstore": true,
		"securityfs": true, "debugfs": true, "tracefs": true, "configfs": true,
		"fusectl": true, "mqueue": true, "hugetlbfs": true, "binfmt_misc": true,
		"autofs": true, "rpc_pipefs": true, "nsfs": true, "ramfs": true,
	}

	seenMount := make(map[string]struct{})
	vols := make([]VolumeDetails, 0)
	var rootTotal, rootUsed, rootFree uint64

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		dev := unescapeMountField(fields[0])
		mount := unescapeMountField(fields[1])
		fsType := fields[2]
		opts := fields[3]

		if _, dup := seenMount[mount]; dup {
			continue
		}
		if pseudoFS[fsType] && mount != "/" {
			continue
		}
		if strings.HasPrefix(mount, "/sys") || strings.HasPrefix(mount, "/proc") || strings.HasPrefix(mount, "/dev") {
			continue
		}

		var st syscall.Statfs_t
		if err := syscall.Statfs(mount, &st); err != nil {
			continue
		}
		bsize := uint64(st.Bsize)
		total := st.Blocks * bsize
		avail := st.Bavail * bsize
		if total == 0 {
			continue
		}
		seenMount[mount] = struct{}{}

		readOnly := false
		for _, opt := range strings.Split(opts, ",") {
			if opt == "ro" {
				readOnly = true
				break
			}
		}

		vols = append(vols, VolumeDetails{
			Name:       dev,
			Mount:      mount,
			FileSystem: fsType,
			Total:      total,
			Available:  avail,
			ReadOnly:   readOnly,
		})
		if mount == "/" {
			rootTotal = total
			if total >= avail {
				rootUsed = total - avail
			}
			rootFree = avail
		}
	}
	sort.Slice(vols, func(i, j int) bool { return vols[i].Mount < vols[j].Mount })
	return vols, rootTotal, rootUsed, rootFree
}

func readLinuxNetCounters() map[string]netCounters {
	res := make(map[string]netCounters)
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return res
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue
		}
		name := strings.TrimSpace(line[:colon])
		if name == "" {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 == nil && err2 == nil {
			res[name] = netCounters{rx: rx, tx: tx}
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
	current := readLinuxNetCounters()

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
		id := readLinuxIdentity()
		m.identity = &id
	}
	cpuUsage := m.readCPUUsageLocked()
	memTotal, memUsed, memFree, memCached, memUnalloc, swapTotal, swapUsed := readLinuxMemoryStats()
	vols, diskTotal, diskUsed, diskFree := readLinuxVolumes()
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
		Uptime:         readLinuxUptime(),
		LoadAvg:        readLinuxLoadAvg(),
		NetworkRxBytes: netRx,
		NetworkTxBytes: netTx,
		DiskTotalBytes: diskTotal,
		DiskUsedBytes:  diskUsed,
		DiskFreeBytes:  diskFree,
	}
}
