//go:build !linux

package node

import (
	"runtime"
	"time"

	"mofrp/pkg/protocol"
)

type SystemMetricsCollector struct {
	startedAt time.Time
}

func NewSystemMetricsCollector() *SystemMetricsCollector {
	return &SystemMetricsCollector{startedAt: time.Now()}
}

func (c *SystemMetricsCollector) Sample() *protocol.NodeHealthMetrics {
	return &protocol.NodeHealthMetrics{
		CPUCores:      runtime.NumCPU(),
		UptimeSeconds: uint64(time.Since(c.startedAt).Seconds()),
	}
}
