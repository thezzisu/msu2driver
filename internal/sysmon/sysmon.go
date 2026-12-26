package sysmon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	gopsnet "github.com/shirou/gopsutil/v4/net"
)

// Collector gathers cross-platform system metrics with rolling sparkline histories.
type Collector struct {
	host       string
	cpuHistory []float64
	memHistory []float64
	maxHist    int
	lastNet    time.Time
	lastSent   uint64
	lastRecv   uint64

	lastCPUCheck time.Time
	rawCPU       float64
	smoothCPU    float64
	cpuPrimed    bool

	smoothMEM float64
	memPrimed bool

	lastGPUCheck time.Time
	gpuNextRetry time.Time
	gpuDisabled  bool
	gpuPct       float64
	gpuOK        bool
}

// New creates a Collector keeping up to maxHist samples for sparklines.
func New(maxHist int) *Collector {
	if maxHist <= 0 {
		maxHist = 40
	}
	h, _ := os.Hostname()
	if idx := strings.IndexByte(h, '.'); idx > 0 {
		h = h[:idx]
	}
	_, _ = cpu.Percent(0, false)
	return &Collector{host: h, maxHist: maxHist}
}

// Snapshot returns a template-friendly map of current host metrics.
// CPU is sampled at >=1s windows and smoothed with an EMA so bars glide calmly
// even when rendering high-FPS pet animations.
func (c *Collector) Snapshot() map[string]any {
	now := time.Now()
	if !c.cpuPrimed || now.Sub(c.lastCPUCheck) >= time.Second {
		c.lastCPUCheck = now
		if vals, err := cpu.Percent(0, false); err == nil && len(vals) > 0 {
			c.rawCPU = clampPct(vals[0])
			if !c.cpuPrimed {
				c.smoothCPU = c.rawCPU
				c.cpuPrimed = true
			} else {
				const alpha = 0.25
				c.smoothCPU = c.smoothCPU*(1-alpha) + c.rawCPU*alpha
			}
		}
	}
	cpuPct := c.smoothCPU
	memPct, memUsedGB, memTotalGB := c.smoothMEM, 0.0, 0.0
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		rawMem := clampPct(vm.UsedPercent)
		if !c.memPrimed {
			c.smoothMEM = rawMem
			c.memPrimed = true
		} else {
			c.smoothMEM = c.smoothMEM*0.8 + rawMem*0.2
		}
		memPct = c.smoothMEM
		memUsedGB = float64(vm.Used) / (1024 * 1024 * 1024)
		memTotalGB = float64(vm.Total) / (1024 * 1024 * 1024)
	}
	diskPct := 0.0
	if du, err := disk.Usage("/"); err == nil && du != nil {
		diskPct = du.UsedPercent
	}
	load1, load5 := 0.0, 0.0
	if av, err := load.Avg(); err == nil && av != nil {
		load1, load5 = av.Load1, av.Load5
	}

	if !c.gpuDisabled && now.Sub(c.lastGPUCheck) >= 2*time.Second && !now.Before(c.gpuNextRetry) {
		c.lastGPUCheck = now
		if pct, ok, permanent := readGPUUsage(); ok {
			c.gpuPct = pct
			c.gpuOK = true
		} else {
			c.gpuPct = 0
			c.gpuOK = false
			if permanent {
				c.gpuDisabled = true
			} else {
				// Avoid spamming subprocesses/kernel logs when GPU probe fails.
				c.gpuNextRetry = now.Add(60 * time.Second)
			}
		}
	}
	gpuText := "N/A"
	if c.gpuOK {
		gpuText = fmt.Sprintf("%.0f%%", c.gpuPct)
	}

	netUpKB, netDownKB := 0.0, 0.0
	if counters, err := gopsnet.IOCounters(false); err == nil && len(counters) > 0 {
		cur := counters[0]
		if !c.lastNet.IsZero() {
			dt := now.Sub(c.lastNet).Seconds()
			if dt > 0 {
				if cur.BytesSent >= c.lastSent {
					netUpKB = float64(cur.BytesSent-c.lastSent) / 1024.0 / dt
				}
				if cur.BytesRecv >= c.lastRecv {
					netDownKB = float64(cur.BytesRecv-c.lastRecv) / 1024.0 / dt
				}
			}
		}
		c.lastNet = now
		c.lastSent = cur.BytesSent
		c.lastRecv = cur.BytesRecv
	}

	c.cpuHistory = appendCap(c.cpuHistory, cpuPct, c.maxHist)
	c.memHistory = appendCap(c.memHistory, memPct, c.maxHist)

	return map[string]any{
		"Host":       c.host,
		"Time":       now.Format("15:04:05"),
		"TimeHM":     now.Format("15:04"),
		"Date":       now.Format("01-02"),
		"CPU":        cpuPct,
		"GPU":        c.gpuPct,
		"GPUOK":      c.gpuOK,
		"GPUText":    gpuText,
		"RAM":        memPct,
		"MEM":        memPct,
		"RAMUsedGB":  memUsedGB,
		"RAMTotalGB": memTotalGB,
		"Disk":       diskPct,
		"Load1":      load1,
		"Load5":      load5,
		"NetUp":      formatRate(netUpKB),
		"NetDown":    formatRate(netDownKB),
		"NetUpKB":    netUpKB,
		"NetDownKB":  netDownKB,
		"CPUHistory": append([]float64(nil), c.cpuHistory...),
		"RAMHistory": append([]float64(nil), c.memHistory...),
		"Title":      c.host,
		"Badge":      "OK",
		"Status":     "running",
	}
}

func readGPUUsage() (float64, bool, bool) {
	// 1. Linux AMD/DRM sysfs (zero subprocess overhead).
	if matches, err := filepath.Glob("/sys/class/drm/card*/device/gpu_busy_percent"); err == nil {
		for _, m := range matches {
			if b, err := os.ReadFile(m); err == nil {
				if v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil {
					return clampPct(v), true, false
				}
			}
		}
	}
	// 2. nvidia-smi (works on Linux & Windows when NVIDIA driver is healthy).
	bin, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return 0, false, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "--query-gpu=utilization.gpu", "--format=csv,noheader,nounits").CombinedOutput()
	if err != nil {
		msg := strings.ToLower(string(out))
		// Stop calling nvidia-smi if driver/library mismatch persists until process restart.
		if strings.Contains(msg, "mismatch") || strings.Contains(msg, "failed to initialize nvml") {
			return 0, false, true
		}
		return 0, false, false
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	v, err := strconv.ParseFloat(line, 64)
	if err != nil {
		return 0, false, false
	}
	return clampPct(v), true, false
}

func clampPct(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func appendCap(s []float64, v float64, max int) []float64 {
	s = append(s, v)
	if len(s) > max {
		s = s[len(s)-max:]
	}
	return s
}

func formatRate(kb float64) string {
	if kb >= 1024 {
		return fmt.Sprintf("%.1fM", kb/1024.0)
	}
	if kb >= 100 {
		return fmt.Sprintf("%.0fK", kb)
	}
	return fmt.Sprintf("%.1fK", kb)
}
