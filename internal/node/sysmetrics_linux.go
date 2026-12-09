//go:build linux

package node

import (
	"bufio"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"mofrp/pkg/protocol"
)

type SystemMetricsCollector struct {
	mu          sync.Mutex
	hasCPU      bool
	prevIdle    uint64
	prevTotal   uint64
	hasNet      bool
	prevRx      uint64
	prevTx      uint64
	prevNetTime time.Time
}

func NewSystemMetricsCollector() *SystemMetricsCollector {
	c := &SystemMetricsCollector{}
	// Prime CPU & network baselines so the very first heartbeat already has meaningful deltas if possible
	if idle, total, ok := readProcCPUStat(); ok {
		c.hasCPU = true
		c.prevIdle = idle
		c.prevTotal = total
	}
	if rx, tx, ok := readProcNetDev(); ok {
		c.hasNet = true
		c.prevRx = rx
		c.prevTx = tx
		c.prevNetTime = time.Now()
	}
	return c
}

func (c *SystemMetricsCollector) Sample() *protocol.NodeHealthMetrics {
	m := &protocol.NodeHealthMetrics{
		CPUCores: runtime.NumCPU(),
	}

	c.mu.Lock()
	if idle, total, ok := readProcCPUStat(); ok {
		if c.hasCPU && total > c.prevTotal {
			dTotal := float64(total - c.prevTotal)
			dIdle := float64(idle - c.prevIdle)
			if dIdle > dTotal {
				dIdle = dTotal
			}
			m.CPUPercent = round1((1.0 - dIdle/dTotal) * 100.0)
		}
		c.hasCPU = true
		c.prevIdle = idle
		c.prevTotal = total
	}

	if rx, tx, ok := readProcNetDev(); ok {
		now := time.Now()
		if c.hasNet {
			dt := now.Sub(c.prevNetTime).Seconds()
			if dt > 0.2 {
				if rx >= c.prevRx {
					m.NetRxBps = uint64(float64(rx-c.prevRx) / dt)
				}
				if tx >= c.prevTx {
					m.NetTxBps = uint64(float64(tx-c.prevTx) / dt)
				}
			}
		}
		c.hasNet = true
		c.prevRx = rx
		c.prevTx = tx
		c.prevNetTime = now
	}
	c.mu.Unlock()

	if used, total, ok := readProcMemInfo(); ok {
		m.MemUsedBytes = used
		m.MemTotalBytes = total
		if total > 0 {
			m.MemPercent = round1(float64(used) / float64(total) * 100.0)
		}
	}

	if used, total, ok := readRootDiskUsage(); ok {
		m.DiskUsedBytes = used
		m.DiskTotalBytes = total
		if total > 0 {
			m.DiskPercent = round1(float64(used) / float64(total) * 100.0)
		}
	}

	if l1, l5, l15, ok := readProcLoadAvg(); ok {
		m.Load1 = l1
		m.Load5 = l5
		m.Load15 = l15
	}

	if up, ok := readProcUptime(); ok {
		m.UptimeSeconds = up
	}

	return m
}

func readProcCPUStat() (idle, total uint64, ok bool) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return 0, 0, false
	}
	fields := strings.Fields(sc.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return 0, 0, false
	}
	var vals []uint64
	for _, s := range fields[1:] {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}
		vals = append(vals, v)
		total += v
	}
	if len(vals) < 4 {
		return 0, 0, false
	}
	idle = vals[3]
	if len(vals) >= 5 {
		idle += vals[4] // iowait
	}
	return idle, total, true
}

func readProcMemInfo() (used, total uint64, ok bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	var memTotalKB, memAvailKB, memFreeKB, buffersKB, cachedKB uint64
	hasAvail := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			memTotalKB = val
		case "MemAvailable:":
			memAvailKB = val
			hasAvail = true
		case "MemFree:":
			memFreeKB = val
		case "Buffers:":
			buffersKB = val
		case "Cached:":
			cachedKB = val
		}
	}
	if memTotalKB == 0 {
		return 0, 0, false
	}
	availKB := memAvailKB
	if !hasAvail {
		availKB = memFreeKB + buffersKB + cachedKB
	}
	if availKB > memTotalKB {
		availKB = memTotalKB
	}
	return (memTotalKB - availKB) * 1024, memTotalKB * 1024, true
}

func readRootDiskUsage() (used, total uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return 0, 0, false
	}
	bsize := uint64(st.Bsize)
	total = st.Blocks * bsize
	free := st.Bavail * bsize
	if free > total {
		free = total
	}
	return total - free, total, true
}

func readProcLoadAvg() (l1, l5, l15 float64, ok bool) {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0, 0, 0, false
	}
	fields := strings.Fields(string(b))
	if len(fields) < 3 {
		return 0, 0, 0, false
	}
	v1, err1 := strconv.ParseFloat(fields[0], 64)
	v5, err2 := strconv.ParseFloat(fields[1], 64)
	v15, err3 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return round2(v1), round2(v5), round2(v15), true
}

func readProcUptime() (uint64, bool) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, false
	}
	fields := strings.Fields(string(b))
	if len(fields) < 1 {
		return 0, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return uint64(v), true
}

func readProcNetDev() (rx, tx uint64, ok bool) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	lineIdx := 0
	for sc.Scan() {
		lineIdx++
		if lineIdx <= 2 {
			continue
		}
		line := strings.TrimSpace(sc.Text())
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		iface := strings.TrimSpace(line[:colon])
		if iface == "lo" || strings.HasPrefix(iface, "veth") || strings.HasPrefix(iface, "docker") || strings.HasPrefix(iface, "br-") {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			continue
		}
		rBytes, err1 := strconv.ParseUint(fields[0], 10, 64)
		tBytes, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 == nil && err2 == nil {
			rx += rBytes
			tx += tBytes
			ok = true
		}
	}
	return rx, tx, ok
}

func round1(v float64) float64 {
	if v < 0 {
		return 0
	}
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	if v < 0 {
		return 0
	}
	return math.Round(v*100) / 100
}
