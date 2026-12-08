//go:build darwin

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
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
	ctlKern               = 1
	kernArgMax            = 8
	kernProcArgs2         = 49
	procPIDListFDs        = 1
	procPIDTaskAllInfo    = 2
	procPIDTBSDInfo       = 3
	procPIDVnodePathInfo  = 9
	procPIDFDSocketInfo   = 3
	proxFDTypeSocket      = 2
	sockInfoIn            = 1
	sockInfoTCP           = 2
	tsiSListen            = 1
	afInet                = 2
	afInet6               = 30
	procPIDPathMax        = 4096
	maxProcArgsBufferSize = 256 * 1024
)

// Typed C ABI structs verified against macOS SDK (<sys/proc_info.h>, <sys/resource.h>).
type darwinProcBSDInfo struct {
	Flags       uint32
	Status      uint32
	XStatus     uint32
	PID         uint32
	PPID        uint32
	UID         uint32
	GID         uint32
	RUID        uint32
	RGID        uint32
	SVUID       uint32
	SVGID       uint32
	RFU1        uint32
	Comm        [16]byte
	Name        [32]byte
	NFiles      uint32
	PGID        uint32
	PJobc       uint32
	ETermDev    uint32
	ETermPGID   uint32
	Nice        int32
	StartTVSec  uint64
	StartTVUSec uint64
}

type darwinProcTaskInfo struct {
	VirtualSize      uint64
	ResidentSize     uint64
	TotalUser        uint64
	TotalSystem      uint64
	ThreadsUser      uint64
	ThreadsSystem    uint64
	Policy           int32
	Faults           int32
	Pageins          int32
	CowFaults        int32
	MessagesSent     int32
	MessagesReceived int32
	SyscallsMach     int32
	SyscallsUnix     int32
	CSw              int32
	ThreadNum        int32
	NumRunning       int32
	Priority         int32
}

type darwinProcTaskAllInfo struct {
	PInfo  darwinProcBSDInfo
	PTInfo darwinProcTaskInfo
}

type darwinRusageInfoV4 struct {
	UUID                      [16]byte
	UserTime                  uint64
	SystemTime                uint64
	PkgIdleWkups              uint64
	InterruptWkups            uint64
	Pageins                   uint64
	WiredSize                 uint64
	ResidentSize              uint64
	PhysFootprint             uint64
	ProcStartAbstime          uint64
	ProcExitAbstime           uint64
	ChildUserTime             uint64
	ChildSystemTime           uint64
	ChildPkgIdleWkups         uint64
	ChildIntWkups             uint64
	ChildPageins              uint64
	ChildElapsedAbst          uint64
	DiskIOBytesRead           uint64
	DiskIOBytesWritten        uint64
	CPUTimeQoSDefault         uint64
	CPUTimeQoSMaintenance     uint64
	CPUTimeQoSBackground      uint64
	CPUTimeQoSUtility         uint64
	CPUTimeQoSLegacy          uint64
	CPUTimeQoSUserInitiated   uint64
	CPUTimeQoSUserInteractive uint64
	BilledSystemTime          uint64
	ServicedSystemTime        uint64
	LogicalWrites             uint64
	LifetimeMaxPhysFootprint  uint64
	Instructions              uint64
	Cycles                    uint64
	BilledEnergy              uint64
	ServicedEnergy            uint64
	IntervalMaxPhysFootprint  uint64
	Unused                    uint64
}

type darwinVnodeInfoPath struct {
	_    [152]byte
	Path [1024]byte
}

type darwinProcVnodePathInfo struct {
	Cdir darwinVnodeInfoPath
	Rdir darwinVnodeInfoPath
}

type darwinProcFDInfo struct {
	FD     int32
	FDType uint32
}

type darwinSocketFDInfo struct {
	FileInfo [136]byte
	SOIStat  [48]byte
	Family   int32
	_        [68]byte
	Kind     int32
	_        [8]byte
	LPortRaw [4]byte
	_        [72]byte
	TCPState int32
	_        [444]byte
}

var (
	procLibOnce      sync.Once
	fnProcListAll    func(buffer unsafe.Pointer, buffersize int32) int32
	fnProcPIDInfo    func(pid int32, flavor int32, arg uint64, buffer unsafe.Pointer, buffersize int32) int32
	fnProcPIDFDInfo  func(pid int32, fd int32, flavor int32, buffer unsafe.Pointer, buffersize int32) int32
	fnProcPIDRUsage  func(pid int32, flavor int32, buffer unsafe.Pointer) int32
	fnProcPIDPath    func(pid int32, buffer unsafe.Pointer, buffersize uint32) int32
	fnMachTimebase   func(info unsafe.Pointer) int32
	fnSysctl         func(name *int32, namelen uint32, oldp unsafe.Pointer, oldlenp *uintptr, newp unsafe.Pointer, newlen uintptr) int32
	fnGetSid         func(pid int32) int32
	timebaseNumer    uint64 = 1
	timebaseDenom    uint64 = 1
	cachedKernArgMax int    = maxProcArgsBufferSize
)

func initProcLib() {
	procLibOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&fnProcListAll, lib, "proc_listallpids")
		purego.RegisterLibFunc(&fnProcPIDInfo, lib, "proc_pidinfo")
		purego.RegisterLibFunc(&fnProcPIDFDInfo, lib, "proc_pidfdinfo")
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
		if fnSysctl != nil {
			mib := [2]int32{ctlKern, kernArgMax}
			var argMax int32
			sz := unsafe.Sizeof(argMax)
			if fnSysctl(&mib[0], 2, unsafe.Pointer(&argMax), &sz, nil, 0) == 0 && argMax > 0 {
				v := int(argMax)
				if v > maxProcArgsBufferSize {
					v = maxProcArgsBufferSize
				}
				if v >= 16384 {
					cachedKernArgMax = v
				}
			}
		}
	})
}

func machTicksToNS(ticks uint64) uint64 {
	if timebaseNumer == timebaseDenom {
		return ticks
	}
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
	root      string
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

func readProcRoot(pid int32) string {
	if fnProcPIDInfo == nil {
		return ""
	}
	var vn darwinProcVnodePathInfo
	ret := fnProcPIDInfo(pid, procPIDVnodePathInfo, 0, unsafe.Pointer(&vn), int32(unsafe.Sizeof(vn)))
	if ret < int32(unsafe.Sizeof(vn)) {
		return ""
	}
	rdir := cStringBytes(vn.Rdir.Path[:])
	if rdir != "" {
		return rdir
	}
	return "/"
}

// readProcArgsAndEnv uses sysctl KERN_PROCARGS2 ({CTL_KERN=1, KERN_PROCARGS2=49, pid})
// with dynamic buffer growth up to KERN_ARGMAX (256 KiB cap) and collects all environ entries.
func readProcArgsAndEnv(pid int32) (string, []string) {
	if fnSysctl == nil {
		return "", []string{}
	}
	mib := [3]int32{ctlKern, kernProcArgs2, pid}
	maxCap := cachedKernArgMax
	if maxCap < 32768 {
		maxCap = maxProcArgsBufferSize
	}
	var data []byte
	for capSize := 16384; capSize <= maxCap; capSize *= 2 {
		buf := make([]byte, capSize)
		size := uintptr(capSize)
		if fnSysctl(&mib[0], 3, unsafe.Pointer(&buf[0]), &size, nil, 0) == 0 && size >= 4 {
			if int(size) < capSize || capSize*2 > maxCap {
				data = buf[:size]
				break
			}
			// Buffer was completely filled; retry with larger capacity in case data was truncated.
			data = buf[:size]
			continue
		}
		if capSize*2 > maxCap && len(data) == 0 {
			return "", []string{}
		}
	}
	if len(data) < 4 {
		return "", []string{}
	}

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
	for pos < len(data) {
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

	var allInfo darwinProcTaskAllInfo
	var ruInfo darwinRusageInfoV4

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
		ret := fnProcPIDInfo(pid, procPIDTaskAllInfo, 0, unsafe.Pointer(&allInfo), int32(unsafe.Sizeof(allInfo)))
		if ret == int32(unsafe.Sizeof(allInfo)) {
			hasTask = true
		} else {
			ret = fnProcPIDInfo(pid, procPIDTBSDInfo, 0, unsafe.Pointer(&allInfo.PInfo), int32(unsafe.Sizeof(allInfo.PInfo)))
			if ret < int32(unsafe.Sizeof(allInfo.PInfo)) {
				continue
			}
		}
		seen[uPID] = struct{}{}

		statusCode := allInfo.PInfo.Status
		ppid := allInfo.PInfo.PPID
		uid := allInfo.PInfo.UID
		comm := cStringBytes(allInfo.PInfo.Comm[:])
		pbiName := cStringBytes(allInfo.PInfo.Name[:])
		startTime := allInfo.PInfo.StartTVSec

		var virtMem, rssMem, totalCPUNS uint64
		var threads *uint32
		if hasTask {
			virtMem = allInfo.PTInfo.VirtualSize
			rssMem = allInfo.PTInfo.ResidentSize
			totalCPUNS = machTicksToNS(allInfo.PTInfo.TotalUser + allInfo.PTInfo.TotalSystem)
			if allInfo.PTInfo.ThreadNum > 0 {
				th := uint32(allInfo.PTInfo.ThreadNum)
				threads = &th
			}
		}

		var diskRead, diskWrite uint64
		if fnProcPIDRUsage != nil && fnProcPIDRUsage(pid, 4, unsafe.Pointer(&ruInfo)) == 0 {
			diskRead = ruInfo.DiskIOBytesRead
			diskWrite = ruInfo.DiskIOBytesWritten
			if totalCPUNS == 0 {
				totalCPUNS = machTicksToNS(ruInfo.UserTime + ruInfo.SystemTime)
			}
			if rssMem == 0 && ruInfo.PhysFootprint > 0 {
				rssMem = ruInfo.PhysFootprint
			}
		}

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
				root:      readProcRoot(pid),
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
			Root:          cached.root,
			VirtualMemory: virtMem,
			StartTime:     startTime,
			RunTime:       runTime,
			DiskUsage:     [2]uint64{dRead, dWrite},
			SessionID:     sidPtr,
			Ports:         []uint16{},
		})
	}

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

// collectPortsByPID inspects socket file descriptors directly via libproc
// (PROC_PIDLISTFDS + PROC_PIDFDSOCKETINFO) with zero subprocess spawning.
func collectPortsByPID() (map[uint32][]uint16, error) {
	initProcLib()
	if fnProcListAll == nil || fnProcPIDInfo == nil || fnProcPIDFDInfo == nil {
		return nil, fmt.Errorf("Local ports could not be read: libproc unavailable")
	}
	count := fnProcListAll(nil, 0)
	if count <= 0 {
		return map[uint32][]uint16{}, nil
	}
	pids := make([]int32, count+64)
	nBytes := fnProcListAll(unsafe.Pointer(&pids[0]), int32(len(pids)*4))
	if nBytes <= 0 {
		return map[uint32][]uint16{}, nil
	}
	numPIDs := int(nBytes) / 4
	if numPIDs > len(pids) {
		numPIDs = len(pids)
	}

	result := make(map[uint32][]uint16)
	fdSize := int32(unsafe.Sizeof(darwinProcFDInfo{}))
	var sockInfo darwinSocketFDInfo
	sockSize := int32(unsafe.Sizeof(sockInfo))

	for i := 0; i < numPIDs; i++ {
		pid := pids[i]
		if pid <= 0 {
			continue
		}
		bufBytes := fnProcPIDInfo(pid, procPIDListFDs, 0, nil, 0)
		if bufBytes <= 0 {
			continue
		}
		numFDs := int(bufBytes/fdSize) + 8
		fds := make([]darwinProcFDInfo, numFDs)
		gotBytes := fnProcPIDInfo(pid, procPIDListFDs, 0, unsafe.Pointer(&fds[0]), int32(len(fds))*fdSize)
		if gotBytes <= 0 {
			continue
		}
		gotFDs := int(gotBytes / fdSize)
		var portSet map[uint16]struct{}
		uPID := uint32(pid)

		for j := 0; j < gotFDs; j++ {
			if fds[j].FDType != proxFDTypeSocket {
				continue
			}
			ret := fnProcPIDFDInfo(pid, fds[j].FD, procPIDFDSocketInfo, unsafe.Pointer(&sockInfo), sockSize)
			if ret < sockSize {
				continue
			}
			if sockInfo.Family != afInet && sockInfo.Family != afInet6 {
				continue
			}
			switch sockInfo.Kind {
			case sockInfoTCP:
				if sockInfo.TCPState != tsiSListen {
					continue
				}
			case sockInfoIn:
				// Bound UDP socket.
			default:
				continue
			}
			port := binary.BigEndian.Uint16(sockInfo.LPortRaw[:2])
			if port == 0 {
				continue
			}
			if portSet == nil {
				portSet = make(map[uint16]struct{})
			}
			if _, ok := portSet[port]; !ok {
				portSet[port] = struct{}{}
				result[uPID] = append(result[uPID], port)
			}
		}
		if len(result[uPID]) > 1 {
			sort.Slice(result[uPID], func(a, b int) bool { return result[uPID][a] < result[uPID][b] })
		}
	}
	return result, nil
}
