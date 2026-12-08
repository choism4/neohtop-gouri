//go:build darwin

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os/exec"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	procPIDTaskAllInfo = 2
	procPIDTBSDInfo    = 3
	rusageInfoV4       = 4
	procPIDPathMax     = 4096
)

var (
	procLibOnce      sync.Once
	fnProcListAll    func(buffer unsafe.Pointer, buffersize int32) int32
	fnProcPIDInfo    func(pid int32, flavor int32, arg uint64, buffer unsafe.Pointer, buffersize int32) int32
	fnProcPIDRUsage  func(pid int32, flavor int32, buffer unsafe.Pointer) int32
	fnProcPIDPath    func(pid int32, buffer unsafe.Pointer, buffersize uint32) int32
	fnMachTimebase   func(info unsafe.Pointer) int32
	fnSysctl         func(name *int32, namelen uint32, oldp unsafe.Pointer, oldlenp *uintptr, newp unsafe.Pointer, newlen uintptr) int32
	fnGetSid         func(pid int32) int32
	timebaseNumer    uint64 = 1
	timebaseDenom    uint64 = 1
)

func initProcLib() {
	procLibOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&fnProcListAll, lib, "proc_listallpids")
		purego.RegisterLibFunc(&fnProcPIDInfo, lib, "proc_pidinfo")
		purego.RegisterLibFunc(&fnProcPIDRUsage, lib, "proc_pid_rusage")
		purego.RegisterLibFunc(&fnProcPIDPath, lib, "proc_pidpath")
		purego.RegisterLibFunc(&fnMachTimebase, lib, "mach_timebase_info")
		purego.RegisterLibFunc(&fnSysctl, lib, "sysctl")
		purego.RegisterLibFunc(&fnGetSid, lib, "getsid")

		var tb [2]uint32
		if fnMachTimebase != nil && fnMachTimebase(unsafe.Pointer(&tb[0])) == 0 && tb[1] != 0 {
			timebaseNumer = uint64(tb[0])
			timebaseDenom = uint64(tb[1])
		}
	})
}

func machTicksToNS(ticks uint64) uint64 {
	if timebaseNumer == timebaseDenom {
		return ticks
	}
	// Avoid overflow on large tick counts.
	q := ticks / timebaseDenom
	r := ticks % timebaseDenom
	return q*timebaseNumer + (r*timebaseNumer)/timebaseDenom
}

type procCPUSample struct {
	startTime uint64
	cpuNS     uint64
	diskRead  uint64
	diskWrite uint64
	at        time.Time
}

type procStaticCache struct {
	startTime uint64
	name      string
	command   string
	exePath   string
	user      string
	environ   []string
}

type ProcessMonitor struct {
	mu          sync.Mutex
	uidNames    map[uint32]string
	prevSamples map[uint32]procCPUSample
	staticCache map[uint32]procStaticCache
}

func NewProcessMonitor() *ProcessMonitor {
	initProcLib()
	pm := &ProcessMonitor{
		uidNames:    make(map[uint32]string),
		prevSamples: make(map[uint32]procCPUSample),
		staticCache: make(map[uint32]procStaticCache),
	}
	// Warm baseline CPU counters so first UI frame already shows real CPU %.
	_, _ = pm.CollectProcesses()
	return pm
}

func (pm *ProcessMonitor) resolveUserLocked(uid uint32) string {
	if name, ok := pm.uidNames[uid]; ok {
		return name
	}
	if u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10)); err == nil && u.Username != "" {
		pm.uidNames[uid] = u.Username
		return u.Username
	}
	s := strconv.FormatUint(uint64(uid), 10)
	pm.uidNames[uid] = s
	return s
}

func cStringBytes(b []byte) string {
	if idx := bytes.IndexByte(b, 0); idx >= 0 {
		return string(b[:idx])
	}
	return string(b)
}

func formatBSDStatus(pbiStatus uint32) string {
	// Darwin BSD proc statuses: SIDL=1, SRUN=2, SSLEEP=3, SSTOP=4, SZOMB=5
	switch pbiStatus {
	case 2:
		return "Running"
	case 3:
		return "Sleeping"
	case 1:
		return "Idle"
	default:
		return "Unknown"
	}
}

func readProcPath(pid int32) string {
	if fnProcPIDPath == nil {
		return ""
	}
	var buf [procPIDPathMax]byte
	n := fnProcPIDPath(pid, unsafe.Pointer(&buf[0]), procPIDPathMax)
	if n <= 0 {
		return ""
	}
	return string(buf[:n])
}

// readProcArgsAndEnv uses sysctl KERN_PROCARGS2 ({CTL_KERN=1, KERN_PROCARGS2=49, pid})
// to extract exact argv and environ for processes owned by the current user.
func readProcArgsAndEnv(pid int32) (string, []string) {
	if fnSysctl == nil {
		return "", []string{}
	}
	mib := [3]int32{1, 49, pid}
	var size uintptr = 16384
	buf := make([]byte, size)
	if fnSysctl(&mib[0], 3, unsafe.Pointer(&buf[0]), &size, nil, 0) != 0 || size < 4 {
		return "", []string{}
	}
	data := buf[:size]
	argc := int(binary.LittleEndian.Uint32(data[0:4]))
	pos := 4

	// Skip exec_path C-string
	for pos < len(data) && data[pos] != 0 {
		pos++
	}
	// Skip trailing NUL padding after exec_path
	for pos < len(data) && data[pos] == 0 {
		pos++
	}

	args := make([]string, 0, argc)
	for i := 0; i < argc && pos < len(data); i++ {
		end := bytes.IndexByte(data[pos:], 0)
		if end < 0 {
			args = append(args, string(data[pos:]))
			pos = len(data)
			break
		}
		args = append(args, string(data[pos:pos+end]))
		pos += end + 1
	}

	env := make([]string, 0)
	for pos < len(data) && len(env) < 64 {
		if data[pos] == 0 {
			pos++
			continue
		}
		end := bytes.IndexByte(data[pos:], 0)
		if end < 0 {
			break
		}
		entry := string(data[pos : pos+end])
		if strings.Contains(entry, "=") {
			env = append(env, entry)
		}
		pos += end + 1
	}
	return strings.Join(args, " "), env
}

func (pm *ProcessMonitor) CollectProcesses() ([]ProcessInfo, error) {
	initProcLib()
	pm.mu.Lock()
	defer pm.mu.Unlock()

	if fnProcListAll == nil || fnProcPIDInfo == nil {
		return []ProcessInfo{}, fmt.Errorf("libproc unavailable")
	}

	count := fnProcListAll(nil, 0)
	if count <= 0 {
		return []ProcessInfo{}, nil
	}
	pids := make([]int32, count+128)
	nBytes := fnProcListAll(unsafe.Pointer(&pids[0]), int32(len(pids)*4))
	if nBytes <= 0 {
		return []ProcessInfo{}, nil
	}
	numPIDs := int(nBytes) / 4
	if numPIDs > len(pids) {
		numPIDs = len(pids)
	}

	now := time.Now()
	nowSec := uint64(now.Unix())
	seen := make(map[uint32]struct{}, numPIDs)
	out := make([]ProcessInfo, 0, numPIDs)

	var allBuf [232]byte
	var ruBuf [296]byte

	for i := 0; i < numPIDs; i++ {
		pid := pids[i]
		if pid <= 0 {
			continue
		}
		uPID := uint32(pid)
		if _, dup := seen[uPID]; dup {
			continue
		}

		hasTask := false
		ret := fnProcPIDInfo(pid, procPIDTaskAllInfo, 0, unsafe.Pointer(&allBuf[0]), int32(len(allBuf)))
		if ret == 232 {
			hasTask = true
		} else {
			ret = fnProcPIDInfo(pid, procPIDTBSDInfo, 0, unsafe.Pointer(&allBuf[0]), 136)
			if ret < 136 {
				continue
			}
		}
		seen[uPID] = struct{}{}

		// proc_bsdinfo offsets (verified against darwin/arm64 SDK headers):
		// pbi_status=4, pbi_pid=12, pbi_ppid=16, pbi_uid=20, pbi_comm=48..64, pbi_name=64..96, pbi_start_tvsec=120
		statusCode := binary.LittleEndian.Uint32(allBuf[4:8])
		ppid := binary.LittleEndian.Uint32(allBuf[16:20])
		uid := binary.LittleEndian.Uint32(allBuf[20:24])
		comm := cStringBytes(allBuf[48:64])
		pbiName := cStringBytes(allBuf[64:96])
		startTime := binary.LittleEndian.Uint64(allBuf[120:128])

		var virtMem, rssMem, totalCPUNS uint64
		var threads *uint32
		if hasTask {
			// proc_taskinfo starts at offset 136 in proc_taskallinfo:
			// pti_virtual_size=0, pti_resident_size=8, pti_total_user=16, pti_total_system=24, pti_threadnum=84
			t := allBuf[136:]
			virtMem = binary.LittleEndian.Uint64(t[0:8])
			rssMem = binary.LittleEndian.Uint64(t[8:16])
			userTicks := binary.LittleEndian.Uint64(t[16:24])
			sysTicks := binary.LittleEndian.Uint64(t[24:32])
			totalCPUNS = machTicksToNS(userTicks + sysTicks)
			th := binary.LittleEndian.Uint32(t[84:88])
			if th > 0 {
				threads = &th
			}
		}

		var diskRead, diskWrite uint64
		if fnProcPIDRUsage != nil && fnProcPIDRUsage(pid, rusageInfoV4, unsafe.Pointer(&ruBuf[0])) == 0 {
			// rusage_info_v4 offsets: ri_user_time=16, ri_system_time=24, ri_phys_footprint=72,
			// ri_diskio_bytesread=144, ri_diskio_byteswritten=152
			ruUser := binary.LittleEndian.Uint64(ruBuf[16:24])
			ruSys := binary.LittleEndian.Uint64(ruBuf[24:32])
			ruPhys := binary.LittleEndian.Uint64(ruBuf[72:80])
			diskRead = binary.LittleEndian.Uint64(ruBuf[144:152])
			diskWrite = binary.LittleEndian.Uint64(ruBuf[152:160])
			if totalCPUNS == 0 {
				totalCPUNS = machTicksToNS(ruUser + ruSys)
			}
			if rssMem == 0 && ruPhys > 0 {
				rssMem = ruPhys
			}
		}

		// Compute real CPU% and disk delta since last sample for this (pid, startTime).
		var cpuPct float32
		var dRead, dWrite uint64
		if prev, ok := pm.prevSamples[uPID]; ok && prev.startTime == startTime {
			dtNS := now.Sub(prev.at).Nanoseconds()
			if dtNS > 0 && totalCPUNS >= prev.cpuNS {
				pct := float64(totalCPUNS-prev.cpuNS) / float64(dtNS) * 100.0
				if pct > 0 {
					cpuPct = float32(pct)
				}
			}
			if diskRead >= prev.diskRead {
				dRead = diskRead - prev.diskRead
			}
			if diskWrite >= prev.diskWrite {
				dWrite = diskWrite - prev.diskWrite
			}
		}
		pm.prevSamples[uPID] = procCPUSample{
			startTime: startTime,
			cpuNS:     totalCPUNS,
			diskRead:  diskRead,
			diskWrite: diskWrite,
			at:        now,
		}

		cached, ok := pm.staticCache[uPID]
		if !ok || cached.startTime != startTime {
			exePath := readProcPath(pid)
			name := pbiName
			if name == "" {
				name = comm
			}
			if exePath != "" {
				base := filepath.Base(exePath)
				if len(base) > len(name) {
					name = base
				}
			}
			if name == "" {
				name = fmt.Sprintf("pid-%d", pid)
			}
			cmdStr, env := readProcArgsAndEnv(pid)
			if cmdStr == "" {
				if exePath != "" {
					cmdStr = exePath
				} else {
					cmdStr = name
				}
			}
			cached = procStaticCache{
				startTime: startTime,
				name:      name,
				command:   cmdStr,
				exePath:   exePath,
				user:      pm.resolveUserLocked(uid),
				environ:   env,
			}
			pm.staticCache[uPID] = cached
		}

		var runTime uint64
		if startTime > 0 && nowSec >= startTime {
			runTime = nowSec - startTime
		}

		var sidPtr *uint32
		if fnGetSid != nil {
			if sid := fnGetSid(pid); sid >= 0 {
				v := uint32(sid)
				sidPtr = &v
			}
		}

		envOut := cached.environ
		if envOut == nil {
			envOut = []string{}
		}

		out = append(out, ProcessInfo{
			GPUUsage:      nil,
			PID:           uPID,
			PPID:          ppid,
			Name:          cached.name,
			CPUUsage:      cpuPct,
			MemoryUsage:   rssMem,
			Status:        formatBSDStatus(statusCode),
			User:          cached.user,
			Command:       cached.command,
			Threads:       threads,
			Environ:       envOut,
			Root:          "",
			VirtualMemory: virtMem,
			StartTime:     startTime,
			RunTime:       runTime,
			DiskUsage:     [2]uint64{dRead, dWrite},
			SessionID:     sidPtr,
			Ports:         []uint16{},
		})
	}

	// Prune exited PIDs from caches.
	for pid := range pm.prevSamples {
		if _, ok := seen[pid]; !ok {
			delete(pm.prevSamples, pid)
			delete(pm.staticCache, pid)
		}
	}

	return out, nil
}

func (pm *ProcessMonitor) ProcessExePath(pid uint32, startTime uint64) string {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if cached, ok := pm.staticCache[pid]; ok && cached.startTime == startTime && cached.exePath != "" {
		return cached.exePath
	}
	return ""
}

func KillProcess(pid uint32) bool {
	if pid == 0 {
		return false
	}
	return syscall.Kill(int(pid), syscall.SIGKILL) == nil
}

// collectPortsByPID collects real local bound TCP LISTEN + UDP ports per PID on demand.
func collectPortsByPID() (map[uint32][]uint16, error) {
	cmd := exec.Command("lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-iUDP", "-F", "pn")
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("Local ports could not be read: %w", err)
	}
	result := make(map[uint32][]uint16)
	seen := make(map[uint32]map[uint16]struct{})
	var currentPID uint32
	for _, line := range strings.Split(string(out), "\n") {
		if len(line) < 2 {
			continue
		}
		switch line[0] {
		case 'p':
			if v, err := strconv.ParseUint(line[1:], 10, 32); err == nil {
				currentPID = uint32(v)
			} else {
				currentPID = 0
			}
		case 'n':
			if currentPID == 0 {
				continue
			}
			// Format: host:port or host:port->remote:port
			spec := line[1:]
			if arrow := strings.Index(spec, "->"); arrow >= 0 {
				spec = spec[:arrow]
			}
			colon := strings.LastIndexByte(spec, ':')
			if colon < 0 {
				continue
			}
			portVal, err := strconv.ParseUint(spec[colon+1:], 10, 16)
			if err != nil || portVal == 0 {
				continue
			}
			port := uint16(portVal)
			if seen[currentPID] == nil {
				seen[currentPID] = make(map[uint16]struct{})
			}
			if _, ok := seen[currentPID][port]; !ok {
				seen[currentPID][port] = struct{}{}
				result[currentPID] = append(result[currentPID], port)
			}
		}
	}
	for pid := range result {
		sort.Slice(result[pid], func(i, j int) bool { return result[pid][i] < result[pid][j] })
	}
	return result, nil
}
