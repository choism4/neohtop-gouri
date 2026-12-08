//go:build windows

package main

import (
	"fmt"
	"sort"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	th32csSnapProcess              = 0x00000002
	processQueryLimitedInformation = 0x1000
	processTerminate               = 0x0001
	tokenQuery                     = 0x0008
	tokenUserClass                 = 1
	afInetWin                      = 2
	afInet6Win                     = 23
	tcpTableOwnerPIDListener       = 3
	udpTableOwnerPID               = 1
)

var (
	winAdvapi32                  = syscall.NewLazyDLL("advapi32.dll")
	procCreateToolhelp32Snapshot = winKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = winKernel32.NewProc("Process32FirstW")
	procProcess32NextW           = winKernel32.NewProc("Process32NextW")
	procQueryFullProcessImgNameW = winKernel32.NewProc("QueryFullProcessImageNameW")
	procGetProcessIoCounters     = winKernel32.NewProc("GetProcessIoCounters")
	procProcessIdToSessionId     = winKernel32.NewProc("ProcessIdToSessionId")
	procGetProcessMemoryInfo     = winPsapi.NewProc("GetProcessMemoryInfo")
	procLookupAccountSidW        = winAdvapi32.NewProc("LookupAccountSidW")
	procGetExtendedTcpTable      = winIphlpapi.NewProc("GetExtendedTcpTable")
	procGetExtendedUdpTable      = winIphlpapi.NewProc("GetExtendedUdpTable")
)

type processEntry32W struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	CntThreads      uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

type processMemoryCountersEx struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
	PrivateUsage               uintptr
}

type winIOCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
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
}

type ProcessMonitor struct {
	mu          sync.Mutex
	prevSamples map[uint32]procCPUSample
	staticCache map[uint32]procStaticCache
}

func NewProcessMonitor() *ProcessMonitor {
	pm := &ProcessMonitor{
		prevSamples: make(map[uint32]procCPUSample),
		staticCache: make(map[uint32]procStaticCache),
	}
	_, _ = pm.CollectProcesses()
	return pm
}

func winFiletimeToUnixSec(ft syscall.Filetime) uint64 {
	const windowsToUnixEpoch = 116444736000000000
	t := filetimeToUint64(ft)
	if t <= windowsToUnixEpoch {
		return 0
	}
	return (t - windowsToUnixEpoch) / 10_000_000
}

func queryProcessExePath(h syscall.Handle) string {
	var buf [1024]uint16
	sz := uint32(len(buf))
	r1, _, _ := procQueryFullProcessImgNameW.Call(
		uintptr(h),
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&sz)),
	)
	if r1 == 0 || sz == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:sz])
}

func queryProcessUser(h syscall.Handle) string {
	var tok syscall.Token
	if syscall.OpenProcessToken(h, tokenQuery, &tok) != nil {
		return ""
	}
	defer tok.Close()

	var needed uint32
	_ = syscall.GetTokenInformation(tok, tokenUserClass, nil, 0, &needed)
	if needed == 0 {
		return ""
	}
	buf := make([]byte, needed)
	if syscall.GetTokenInformation(tok, tokenUserClass, &buf[0], needed, &needed) != nil {
		return ""
	}
	sid := *(*uintptr)(unsafe.Pointer(&buf[0]))
	if sid == 0 {
		return ""
	}
	var nameBuf [256]uint16
	var domBuf [256]uint16
	nameLen := uint32(len(nameBuf))
	domLen := uint32(len(domBuf))
	var use uint32
	r1, _, _ := procLookupAccountSidW.Call(
		0,
		sid,
		uintptr(unsafe.Pointer(&nameBuf[0])),
		uintptr(unsafe.Pointer(&nameLen)),
		uintptr(unsafe.Pointer(&domBuf[0])),
		uintptr(unsafe.Pointer(&domLen)),
		uintptr(unsafe.Pointer(&use)),
	)
	if r1 == 0 {
		return ""
	}
	return syscall.UTF16ToString(nameBuf[:nameLen])
}

func (pm *ProcessMonitor) CollectProcesses() ([]ProcessInfo, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	snapHandle, _, err := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snapHandle == 0 || snapHandle == ^uintptr(0) {
		return nil, fmt.Errorf("CreateToolhelp32Snapshot failed: %v", err)
	}
	defer syscall.CloseHandle(syscall.Handle(snapHandle))

	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	r1, _, _ := procProcess32FirstW.Call(snapHandle, uintptr(unsafe.Pointer(&entry)))
	if r1 == 0 {
		return []ProcessInfo{}, nil
	}

	now := time.Now()
	nowSec := uint64(now.Unix())
	seen := make(map[uint32]struct{})
	out := make([]ProcessInfo, 0, 128)

	for {
		pid := entry.ProcessID
		if pid != 0 {
			seen[pid] = struct{}{}
			name := syscall.UTF16ToString(entry.ExeFile[:])
			if name == "" {
				name = fmt.Sprintf("pid-%d", pid)
			}

			var startSec, totalCPUNS, rssMem, virtMem, diskRead, diskWrite uint64
			var exePath, owner string

			h, openErr := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
			if openErr == nil {
				var cTime, eTime, kTime, uTime syscall.Filetime
				if syscall.GetProcessTimes(h, &cTime, &eTime, &kTime, &uTime) == nil {
					startSec = winFiletimeToUnixSec(cTime)
					totalCPUNS = (filetimeToUint64(kTime) + filetimeToUint64(uTime)) * 100
				}
				var mc processMemoryCountersEx
				mc.Cb = uint32(unsafe.Sizeof(mc))
				if m1, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mc)), uintptr(mc.Cb)); m1 != 0 {
					rssMem = uint64(mc.WorkingSetSize)
					virtMem = uint64(mc.PrivateUsage)
				}
				var ioc winIOCounters
				if i1, _, _ := procGetProcessIoCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&ioc))); i1 != 0 {
					diskRead = ioc.ReadTransferCount
					diskWrite = ioc.WriteTransferCount
				}
				exePath = queryProcessExePath(h)
				owner = queryProcessUser(h)
				_ = syscall.CloseHandle(h)
			}

			var cpuPct float32
			var dRead, dWrite uint64
			if prev, ok := pm.prevSamples[pid]; ok && prev.startTime == startSec {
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
			pm.prevSamples[pid] = procCPUSample{
				startTime: startSec,
				cpuNS:     totalCPUNS,
				diskRead:  diskRead,
				diskWrite: diskWrite,
				at:        now,
			}

			cached, ok := pm.staticCache[pid]
			if !ok || cached.startTime != startSec {
				cmd := exePath
				if cmd == "" {
					cmd = name
				}
				cached = procStaticCache{
					startTime: startSec,
					name:      name,
					command:   cmd,
					exePath:   exePath,
					user:      owner,
				}
				pm.staticCache[pid] = cached
			}

			var sidPtr *uint32
			var sid uint32
			if s1, _, _ := procProcessIdToSessionId.Call(uintptr(pid), uintptr(unsafe.Pointer(&sid))); s1 != 0 {
				v := sid
				sidPtr = &v
			}
			var threads *uint32
			if entry.CntThreads > 0 {
				th := entry.CntThreads
				threads = &th
			}
			var runTime uint64
			if startSec > 0 && nowSec >= startSec {
				runTime = nowSec - startSec
			}

			out = append(out, ProcessInfo{
				GPUUsage:      nil,
				PID:           pid,
				PPID:          entry.ParentProcessID,
				Name:          cached.name,
				CPUUsage:      cpuPct,
				MemoryUsage:   rssMem,
				Status:        "Running",
				User:          cached.user,
				Command:       cached.command,
				Threads:       threads,
				Environ:       []string{},
				Root:          "",
				VirtualMemory: virtMem,
				StartTime:     startSec,
				RunTime:       runTime,
				DiskUsage:     [2]uint64{dRead, dWrite},
				SessionID:     sidPtr,
				Ports:         []uint16{},
			})
		}

		entry.Size = uint32(unsafe.Sizeof(entry))
		nextR, _, _ := procProcess32NextW.Call(snapHandle, uintptr(unsafe.Pointer(&entry)))
		if nextR == 0 {
			break
		}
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
	h, err := syscall.OpenProcess(processTerminate, false, pid)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	return syscall.TerminateProcess(h, 1) == nil
}

func netPortFromDWORD(dw uint32) uint16 {
	return uint16(((dw & 0xff) << 8) | ((dw >> 8) & 0xff))
}

func collectPortsByPID() (map[uint32][]uint16, error) {
	result := make(map[uint32][]uint16)
	seen := make(map[uint32]map[uint16]struct{})
	addPort := func(pid uint32, port uint16) {
		if pid == 0 || port == 0 {
			return
		}
		if seen[pid] == nil {
			seen[pid] = make(map[uint16]struct{})
		}
		if _, ok := seen[pid][port]; !ok {
			seen[pid][port] = struct{}{}
			result[pid] = append(result[pid], port)
		}
	}

	type tableSpec struct {
		isTCP  bool
		af     uint32
		rowSz  uintptr
		portOf uintptr
		pidOf  uintptr
	}
	specs := []tableSpec{
		{isTCP: true, af: afInetWin, rowSz: 24, portOf: 8, pidOf: 20},
		{isTCP: true, af: afInet6Win, rowSz: 56, portOf: 20, pidOf: 52},
		{isTCP: false, af: afInetWin, rowSz: 12, portOf: 4, pidOf: 8},
		{isTCP: false, af: afInet6Win, rowSz: 28, portOf: 20, pidOf: 24},
	}

	for _, sp := range specs {
		fn := procGetExtendedUdpTable
		class := uint32(udpTableOwnerPID)
		if sp.isTCP {
			fn = procGetExtendedTcpTable
			class = tcpTableOwnerPIDListener
		}
		var sz uint32
		_, _, _ = fn.Call(0, uintptr(unsafe.Pointer(&sz)), 0, uintptr(sp.af), uintptr(class), 0)
		if sz < 4 {
			continue
		}
		buf := make([]byte, uintptr(sz)+sp.rowSz)
		r1, _, _ := fn.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)), 0, uintptr(sp.af), uintptr(class), 0)
		if r1 != 0 {
			continue
		}
		count := *(*uint32)(unsafe.Pointer(&buf[0]))
		off := uintptr(4)
		for i := uint32(0); i < count; i++ {
			if off+sp.rowSz > uintptr(len(buf)) {
				break
			}
			portDW := *(*uint32)(unsafe.Pointer(&buf[off+sp.portOf]))
			pid := *(*uint32)(unsafe.Pointer(&buf[off+sp.pidOf]))
			addPort(pid, netPortFromDWORD(portDW))
			off += sp.rowSz
		}
	}

	for pid := range result {
		if len(result[pid]) > 1 {
			sort.Slice(result[pid], func(i, j int) bool { return result[pid][i] < result[pid][j] })
		}
	}
	return result, nil
}
