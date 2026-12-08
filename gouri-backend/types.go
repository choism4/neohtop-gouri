package main

// Exact JSON schemas matching Abdenasser/neohtop src/lib/types/index.ts
// and src-tauri/src/{monitoring/types.rs, sampling.rs, gpu/mod.rs, native_icons/mod.rs}.

type ProcessInfo struct {
	GPUUsage      *float32  `json:"gpu_usage"`
	PID           uint32    `json:"pid"`
	PPID          uint32    `json:"ppid"`
	Name          string    `json:"name"`
	CPUUsage      float32   `json:"cpu_usage"`
	MemoryUsage   uint64    `json:"memory_usage"`
	Status        string    `json:"status"`
	User          string    `json:"user"`
	Command       string    `json:"command"`
	Threads       *uint32   `json:"threads"`
	Environ       []string  `json:"environ"`
	Root          string    `json:"root"`
	VirtualMemory uint64    `json:"virtual_memory"`
	StartTime     uint64    `json:"start_time"`
	RunTime       uint64    `json:"run_time"`
	DiskUsage     [2]uint64 `json:"disk_usage"`
	SessionID     *uint32   `json:"session_id"`
	Ports         []uint16  `json:"ports"`
}

type SystemIdentity struct {
	CPUModel      *string `json:"cpu_model"`
	PhysicalCores *int    `json:"physical_cores"`
	Architecture  string  `json:"architecture"`
	Platform      string  `json:"platform"`
	OSVersion     *string `json:"os_version"`
	KernelVersion *string `json:"kernel_version"`
}

type VolumeDetails struct {
	Name       string `json:"name"`
	Mount      string `json:"mount"`
	FileSystem string `json:"file_system"`
	Total      uint64 `json:"total"`
	Available  uint64 `json:"available"`
	ReadOnly   bool   `json:"read_only"`
}

type InterfaceDetails struct {
	Name          string  `json:"name"`
	Received      *uint64 `json:"received"`
	Sent          *uint64 `json:"sent"`
	ReceivedTotal uint64  `json:"received_total"`
	SentTotal     uint64  `json:"sent_total"`
}

type ResourceDetails struct {
	Identity          SystemIdentity     `json:"identity"`
	MemoryUnallocated uint64             `json:"memory_unallocated"`
	SwapTotal         uint64             `json:"swap_total"`
	SwapUsed          uint64             `json:"swap_used"`
	Volumes           []VolumeDetails    `json:"volumes"`
	Interfaces        []InterfaceDetails `json:"interfaces"`
}

type SystemStats struct {
	Details        ResourceDetails `json:"details"`
	CPUUsage       []float32       `json:"cpu_usage"`
	MemoryTotal    uint64          `json:"memory_total"`
	MemoryUsed     uint64          `json:"memory_used"`
	MemoryFree     uint64          `json:"memory_free"`
	MemoryCached   uint64          `json:"memory_cached"`
	Uptime         uint64          `json:"uptime"`
	LoadAvg        [3]float64      `json:"load_avg"`
	NetworkRxBytes *uint64         `json:"network_rx_bytes"`
	NetworkTxBytes *uint64         `json:"network_tx_bytes"`
	DiskTotalBytes uint64          `json:"disk_total_bytes"`
	DiskUsedBytes  uint64          `json:"disk_used_bytes"`
	DiskFreeBytes  uint64          `json:"disk_free_bytes"`
}

type GpuDevice struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Vendor       string   `json:"vendor"`
	Utilization  *float64 `json:"utilization"`
	MemoryUsed   *uint64  `json:"memory_used"`
	MemoryTotal  *uint64  `json:"memory_total"`
	MemoryKind   string   `json:"memory_kind"`
	Temperature  *float64 `json:"temperature"`
	PowerWatts   *float64 `json:"power_watts"`
	CoreClockMHz *uint64  `json:"core_clock_mhz"`
	Cores        *uint64  `json:"cores"`
	Source       string   `json:"source"`
}

type Frame struct {
	CapturedAt uint64        `json:"captured_at"`
	Sequence   uint64        `json:"sequence"`
	Processes  []ProcessInfo `json:"processes"`
	Stats      SystemStats   `json:"stats"`
	GPUs       []GpuDevice   `json:"gpus"`
}

type Sample struct {
	Timestamp uint64              `json:"timestamp"`
	Interval  uint64              `json:"interval"`
	CPU       *float64            `json:"cpu"`
	Memory    *float64            `json:"memory"`
	Received  *uint64             `json:"received"`
	Sent      *uint64             `json:"sent"`
	GPUs      map[string]*float64 `json:"gpus"`
}

type Snapshot struct {
	PortError *string  `json:"port_error"`
	Frame     *Frame   `json:"frame"`
	History   []Sample `json:"history"`
	Paused    bool     `json:"paused"`
	Interval  uint64   `json:"interval"`
	Error     *string  `json:"error"`
}

type BusyProcess struct {
	PID         uint32  `json:"pid"`
	StartTime   uint64  `json:"start_time"`
	Name        string  `json:"name"`
	CPUUsage    float32 `json:"cpu_usage"`
	MemoryUsage uint64  `json:"memory_usage"`
}

type Overview struct {
	CapturedAt uint64        `json:"captured_at"`
	Stats      SystemStats   `json:"stats"`
	GPUs       []GpuDevice   `json:"gpus"`
	History    []Sample      `json:"history"`
	Processes  []BusyProcess `json:"processes"`
	Paused     bool          `json:"paused"`
	Interval   uint64        `json:"interval"`
	Error      *string       `json:"error"`
}

type IconRequest struct {
	PID       uint32 `json:"pid"`
	StartTime uint64 `json:"start_time"`
}

type IconReply struct {
	PID       uint32  `json:"pid"`
	StartTime uint64  `json:"start_time"`
	Icon      *string `json:"icon"`
}

type ProcessTarget struct {
	PID       uint32 `json:"pid"`
	StartTime uint64 `json:"start_time"`
}
