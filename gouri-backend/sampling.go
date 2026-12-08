package main

import (
	"errors"
	"math"
	"sort"
	"sync"
	"time"
)

func nowMS() uint64 {
	return uint64(time.Now().UnixMilli())
}

func clampInterval(ms uint64) uint64 {
	if ms == 1000 {
		return 1500
	}
	if ms < 1500 {
		return 1500
	}
	if ms > 30000 {
		return 30000
	}
	return ms
}

func gapSample(timestamp, interval uint64) Sample {
	return Sample{
		Timestamp: timestamp,
		Interval:  interval,
		GPUs:      map[string]*float64{},
	}
}

func sampleFromFrame(frame *Frame, interval uint64) Sample {
	s := gapSample(frame.CapturedAt, interval)
	stats := &frame.Stats
	if len(stats.CPUUsage) > 0 {
		sum := 0.0
		finite := true
		for _, v := range stats.CPUUsage {
			fv := float64(v)
			if math.IsNaN(fv) || math.IsInf(fv, 0) {
				finite = false
				break
			}
			sum += fv
		}
		if finite {
			avg := sum / float64(len(stats.CPUUsage))
			if avg < 0 {
				avg = 0
			} else if avg > 100 {
				avg = 100
			}
			s.CPU = &avg
		}
	}
	if stats.MemoryTotal > 0 {
		pct := (float64(stats.MemoryUsed) / float64(stats.MemoryTotal)) * 100.0
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		s.Memory = &pct
	}
	s.Received = stats.NetworkRxBytes
	s.Sent = stats.NetworkTxBytes
	for _, g := range frame.GPUs {
		if g.Utilization != nil {
			v := *g.Utilization
			s.GPUs[g.ID] = &v
		} else {
			s.GPUs[g.ID] = nil
		}
	}
	return s
}

func appendHistory(history []Sample, sample Sample) []Sample {
	ts := sample.Timestamp
	if n := len(history); n > 0 && history[n-1].Timestamp > ts {
		history = history[:0]
	}
	if n := len(history); n > 0 {
		last := history[n-1]
		maxInt := last.Interval
		if sample.Interval > maxInt {
			maxInt = sample.Interval
		}
		if ts > last.Timestamp && (ts-last.Timestamp) > (maxInt*5/2) {
			history = append(history, gapSample(last.Timestamp+(ts-last.Timestamp)/2, sample.Interval))
		}
	}
	if n := len(history); n > 0 && history[n-1].Timestamp == ts {
		history = history[:n-1]
	}
	history = append(history, sample)

	cutoff := uint64(0)
	if ts > 120000 {
		cutoff = ts - 120000
	}
	for len(history) > 160 || (len(history) > 0 && history[0].Timestamp < cutoff) {
		history = history[1:]
	}
	return history
}

// SamplingHub matches src-tauri/src/sampling.rs Hub: shared interval-gated capture + bounded history.
type SamplingHub struct {
	mu          sync.Mutex
	frame       *Frame
	processGPU  bool
	history     []Sample
	interval    uint64
	paused      bool
	lastAttempt time.Time
	hasAttempt  bool
	sequence    uint64
	lastErr     *string

	sysMon  *SystemMonitor
	procMon *ProcessMonitor
	gpuMon  *GPUMonitor
}

func NewSamplingHub(sysMon *SystemMonitor, procMon *ProcessMonitor, gpuMon *GPUMonitor) *SamplingHub {
	return &SamplingHub{
		history:  make([]Sample, 0, 160),
		interval: 3000,
		sysMon:   sysMon,
		procMon:  procMon,
		gpuMon:   gpuMon,
	}
}

func (h *SamplingHub) dueLocked() bool {
	if h.frame == nil {
		return true
	}
	if h.paused {
		return false
	}
	if !h.hasAttempt {
		return true
	}
	return time.Since(h.lastAttempt) >= time.Duration(h.interval)*time.Millisecond
}

func (h *SamplingHub) Pause(paused bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.paused == paused {
		return
	}
	h.paused = paused
	h.history = appendHistory(h.history, gapSample(nowMS(), h.interval))
	if !paused && h.hasAttempt && time.Since(h.lastAttempt) >= 1500*time.Millisecond {
		h.hasAttempt = false
	}
}

func (h *SamplingHub) SetInterval(ms uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.interval = clampInterval(ms)
}

func (h *SamplingHub) SetProcessGPU(include bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.processGPU = include
}

func (h *SamplingHub) Read() (*Snapshot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.dueLocked() {
		h.lastAttempt = time.Now()
		h.hasAttempt = true
		frame, err := h.captureLocked()
		if err != nil {
			msg := err.Error()
			h.history = appendHistory(h.history, gapSample(nowMS(), h.interval))
			h.lastErr = &msg
		} else {
			h.history = appendHistory(h.history, sampleFromFrame(frame, h.interval))
			h.frame = frame
			h.lastErr = nil
		}
	}

	if h.frame == nil {
		if h.lastErr != nil {
			return nil, errors.New(*h.lastErr)
		}
		return nil, errors.New("No system readings yet")
	}

	histCopy := make([]Sample, len(h.history))
	copy(histCopy, h.history)

	var errCopy *string
	if h.lastErr != nil {
		s := *h.lastErr
		errCopy = &s
	}

	return &Snapshot{
		PortError: nil,
		Frame:     h.frame,
		History:   histCopy,
		Paused:    h.paused,
		Interval:  h.interval,
		Error:     errCopy,
	}, nil
}

func (h *SamplingHub) LatestFrame() *Frame {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.frame
}

func (h *SamplingHub) captureLocked() (*Frame, error) {
	procs, err := h.procMon.CollectProcesses()
	if err != nil {
		return nil, err
	}
	stats := h.sysMon.CollectStats()
	gpus := h.gpuMon.Collect()
	if gpus == nil {
		gpus = []GpuDevice{}
	}
	h.sequence++
	return &Frame{
		CapturedAt: nowMS(),
		Sequence:   h.sequence,
		Processes:  procs,
		Stats:      stats,
		GPUs:       gpus,
	}, nil
}

func (s *Snapshot) ToOverview() Overview {
	procs := make([]ProcessInfo, len(s.Frame.Processes))
	copy(procs, s.Frame.Processes)
	sort.Slice(procs, func(i, j int) bool {
		if procs[i].CPUUsage != procs[j].CPUUsage {
			return procs[i].CPUUsage > procs[j].CPUUsage
		}
		if procs[i].MemoryUsage != procs[j].MemoryUsage {
			return procs[i].MemoryUsage > procs[j].MemoryUsage
		}
		return procs[i].PID < procs[j].PID
	})
	limit := 5
	if len(procs) < limit {
		limit = len(procs)
	}
	busy := make([]BusyProcess, 0, limit)
	for i := 0; i < limit; i++ {
		p := procs[i]
		busy = append(busy, BusyProcess{
			PID:         p.PID,
			StartTime:   p.StartTime,
			Name:        p.Name,
			CPUUsage:    p.CPUUsage,
			MemoryUsage: p.MemoryUsage,
		})
	}
	gpus := s.Frame.GPUs
	if gpus == nil {
		gpus = []GpuDevice{}
	}
	history := s.History
	if history == nil {
		history = []Sample{}
	}
	return Overview{
		CapturedAt: s.Frame.CapturedAt,
		Stats:      s.Frame.Stats,
		GPUs:       gpus,
		History:    history,
		Processes:  busy,
		Paused:     s.Paused,
		Interval:   s.Interval,
		Error:      s.Error,
	}
}
