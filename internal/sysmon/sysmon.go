package sysmon

import (
	"fmt"
	"os"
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
	// Prime CPU percent delta.
	_, _ = cpu.Percent(0, false)
	return &Collector{host: h, maxHist: maxHist}
}

// Snapshot returns a template-friendly map of current host metrics.
func (c *Collector) Snapshot() map[string]any {
	now := time.Now()
	cpuPct := 0.0
	if vals, err := cpu.Percent(0, false); err == nil && len(vals) > 0 {
		cpuPct = vals[0]
	}
	memPct, memUsedGB, memTotalGB := 0.0, 0.0, 0.0
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		memPct = vm.UsedPercent
		memUsedGB = float64(vm.Used) / (1024 * 1024 * 1024)
		memTotalGB = float64(vm.Total) / (1024 * 1024 * 1024)
	}
	diskPct, diskPath := 0.0, "/"
	if du, err := disk.Usage(diskPath); err == nil && du != nil {
		diskPct = du.UsedPercent
	}
	load1, load5 := 0.0, 0.0
	if av, err := load.Avg(); err == nil && av != nil {
		load1, load5 = av.Load1, av.Load5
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
		"RAM":        memPct,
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
