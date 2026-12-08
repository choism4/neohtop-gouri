//go:build linux

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const linuxClkTck = 100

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
	bootTime    uint64
	uidNames    map[uint32]string
	prevSamples map[uint32]procCPUSample
	staticCache map[uint32]procStaticCache
}

func NewProcessMonitor() *ProcessMonitor {
	pm := &ProcessMonitor{
		bootTime:    readLinuxBootTime(),
		uidNames:    make(map[uint32]string),
		prevSamples: make(map[uint32]procCPUSample),
		staticCache: make(map[uint32]procStaticCache),
	}
	_, _ = pm.CollectProcesses()
	return pm
}

func readLinuxBootTime() uint64 {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "btime ") {
			v, _ := strconv.ParseUint(strings.TrimSpace(strings.TrimPrefix(line, "btime ")), 10, 64)
			return v
		}
	}
	return 0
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

func formatLinuxProcState(state string) string {
	switch state {
	case "R":
		return "Running"
	case "S", "D":
		return "Sleeping"
	case "I":
		return "Idle"
	default:
		return "Unknown"
	}
}

func readLinuxNullStrings(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	parts := bytes.Split(raw, []byte{0})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			out = append(out, string(p))
		}
	}
	return out
}

func (pm *ProcessMonitor) CollectProcesses() ([]ProcessInfo, error) {
	pm.mu.Lock()
	defer pm.mu.Unlock()

	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}

	now := time.Now()
	nowSec := uint64(now.Unix())
	seen := make(map[uint32]struct{}, len(entries))
	out := make([]ProcessInfo, 0, len(entries))

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid64, err := strconv.ParseUint(entry.Name(), 10, 32)
		if err != nil || pid64 == 0 {
			continue
		}
		uPID := uint32(pid64)
		procDir := "/proc/" + entry.Name()

		statBytes, err := os.ReadFile(procDir + "/stat")
		if err != nil {
			continue
		}
		statStr := string(statBytes)
		lparen := strings.IndexByte(statStr, '(')
		rparen := strings.LastIndexByte(statStr, ')')
		if lparen < 0 || rparen <= lparen {
			continue
		}
		comm := statStr[lparen+1 : rparen]
		fields := strings.Fields(statStr[rparen+1:])
		if len(fields) < 20 {
			continue
		}
		// fields[0]=state, [1]=ppid, [3]=session, [11]=utime, [12]=stime, [17]=num_threads, [19]=starttime
		state := formatLinuxProcState(fields[0])
		ppid64, _ := strconv.ParseUint(fields[1], 10, 32)
		sess64, sessErr := strconv.ParseUint(fields[3], 10, 32)
		utime, _ := strconv.ParseUint(fields[11], 10, 64)
		stime, _ := strconv.ParseUint(fields[12], 10, 64)
		threads64, thErr := strconv.ParseUint(fields[17], 10, 32)
		startTicks, _ := strconv.ParseUint(fields[19], 10, 64)

		startSec := pm.bootTime + startTicks/linuxClkTck
		totalCPUNS := (utime + stime) * (1_000_000_000 / linuxClkTck)

		var uid uint32
		var virtMem, rssMem uint64
		if statusBytes, err := os.ReadFile(procDir + "/status"); err == nil {
			sc := bufio.NewScanner(bytes.NewReader(statusBytes))
			for sc.Scan() {
				line := sc.Text()
				switch {
				case strings.HasPrefix(line, "Uid:"):
					fs := strings.Fields(line[4:])
					if len(fs) > 0 {
						u, _ := strconv.ParseUint(fs[0], 10, 32)
						uid = uint32(u)
					}
				case strings.HasPrefix(line, "VmSize:"):
					fs := strings.Fields(line[7:])
					if len(fs) > 0 {
						v, _ := strconv.ParseUint(fs[0], 10, 64)
						virtMem = v * 1024
					}
				case strings.HasPrefix(line, "VmRSS:"):
					fs := strings.Fields(line[6:])
					if len(fs) > 0 {
						v, _ := strconv.ParseUint(fs[0], 10, 64)
						rssMem = v * 1024
					}
				}
			}
		}

		var diskRead, diskWrite uint64
		if ioBytes, err := os.ReadFile(procDir + "/io"); err == nil {
			sc := bufio.NewScanner(bytes.NewReader(ioBytes))
			for sc.Scan() {
				line := sc.Text()
				if strings.HasPrefix(line, "read_bytes:") {
					diskRead, _ = strconv.ParseUint(strings.TrimSpace(line[11:]), 10, 64)
				} else if strings.HasPrefix(line, "write_bytes:") {
					diskWrite, _ = strconv.ParseUint(strings.TrimSpace(line[12:]), 10, 64)
				}
			}
		}

		seen[uPID] = struct{}{}

		var cpuPct float32
		var dRead, dWrite uint64
		if prev, ok := pm.prevSamples[uPID]; ok && prev.startTime == startSec {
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
			startTime: startSec,
			cpuNS:     totalCPUNS,
			diskRead:  diskRead,
			diskWrite: diskWrite,
			at:        now,
		}

		cached, ok := pm.staticCache[uPID]
		if !ok || cached.startTime != startSec {
			exePath, _ := os.Readlink(procDir + "/exe")
			rootPath, _ := os.Readlink(procDir + "/root")
			cmdArgs := readLinuxNullStrings(procDir + "/cmdline")
			cmdStr := strings.Join(cmdArgs, " ")
			name := comm
			if exePath != "" {
				base := filepath.Base(exePath)
				if len(base) > len(name) {
					name = base
				}
			}
			if name == "" {
				name = fmt.Sprintf("pid-%d", uPID)
			}
			if cmdStr == "" {
				if exePath != "" {
					cmdStr = exePath
				} else {
					cmdStr = name
				}
			}
			env := readLinuxNullStrings(procDir + "/environ")
			if env == nil {
				env = []string{}
			}
			cached = procStaticCache{
				startTime: startSec,
				name:      name,
				command:   cmdStr,
				exePath:   exePath,
				root:      rootPath,
				user:      pm.resolveUserLocked(uid),
				environ:   env,
			}
			pm.staticCache[uPID] = cached
		}

		var threads *uint32
		if thErr == nil && threads64 > 0 {
			th := uint32(threads64)
			threads = &th
		}
		var sidPtr *uint32
		if sessErr == nil {
			sid := uint32(sess64)
			sidPtr = &sid
		}
		var runTime uint64
		if startSec > 0 && nowSec >= startSec {
			runTime = nowSec - startSec
		}

		out = append(out, ProcessInfo{
			GPUUsage:      nil,
			PID:           uPID,
			PPID:          uint32(ppid64),
			Name:          cached.name,
			CPUUsage:      cpuPct,
			MemoryUsage:   rssMem,
			Status:        state,
			User:          cached.user,
			Command:       cached.command,
			Threads:       threads,
			Environ:       cached.environ,
			Root:          cached.root,
			VirtualMemory: virtMem,
			StartTime:     startSec,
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

func parseProcNetPorts(path string, listenOnly bool, out map[uint64]uint16) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		if listenOnly && fields[3] != "0A" {
			continue
		}
		colon := strings.LastIndexByte(fields[1], ':')
		if colon < 0 {
			continue
		}
		port64, err := strconv.ParseUint(fields[1][colon+1:], 16, 16)
		if err != nil || port64 == 0 {
			continue
		}
		inode, err := strconv.ParseUint(fields[9], 10, 64)
		if err == nil && inode > 0 {
			out[inode] = uint16(port64)
		}
	}
}

func collectPortsByPID() (map[uint32][]uint16, error) {
	inodePorts := make(map[uint64]uint16)
	parseProcNetPorts("/proc/net/tcp", true, inodePorts)
	parseProcNetPorts("/proc/net/tcp6", true, inodePorts)
	parseProcNetPorts("/proc/net/udp", false, inodePorts)
	parseProcNetPorts("/proc/net/udp6", false, inodePorts)

	result := make(map[uint32][]uint16)
	if len(inodePorts) == 0 {
		return result, nil
	}

	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid64, err := strconv.ParseUint(e.Name(), 10, 32)
		if err != nil || pid64 == 0 {
			continue
		}
		uPID := uint32(pid64)
		fdDir := "/proc/" + e.Name() + "/fd"
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		var seen map[uint16]struct{}
		for _, fd := range fds {
			target, err := os.Readlink(fdDir + "/" + fd.Name())
			if err != nil || !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
				continue
			}
			inode, err := strconv.ParseUint(target[8:len(target)-1], 10, 64)
			if err != nil {
				continue
			}
			port, ok := inodePorts[inode]
			if !ok {
				continue
			}
			if seen == nil {
				seen = make(map[uint16]struct{})
			}
			if _, dup := seen[port]; !dup {
				seen[port] = struct{}{}
				result[uPID] = append(result[uPID], port)
			}
		}
		if len(result[uPID]) > 1 {
			sort.Slice(result[uPID], func(i, j int) bool { return result[uPID][i] < result[uPID][j] })
		}
	}
	return result, nil
}
