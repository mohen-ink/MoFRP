package node

import (
	"bytes"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	frplog "github.com/fatedier/frp/pkg/util/log"
	goliblog "github.com/fatedier/golib/log"

	"mofrp/pkg/protocol"
)

// NodeLogBuffer captures recent mofrp-node and embedded frps log lines in a bounded ring buffer.
type NodeLogBuffer struct {
	mu      sync.Mutex
	entries []protocol.NodeLogEntry
	max     int
	partial bytes.Buffer
}

var (
	defaultLogBufOnce sync.Once
	defaultLogBuf     *NodeLogBuffer
)

func DefaultLogBuffer() *NodeLogBuffer {
	defaultLogBufOnce.Do(func() {
		defaultLogBuf = NewNodeLogBuffer(500)
	})
	return defaultLogBuf
}

func NewNodeLogBuffer(max int) *NodeLogBuffer {
	if max <= 0 {
		max = 500
	}
	return &NodeLogBuffer{
		entries: make([]protocol.NodeLogEntry, 0, max),
		max:     max,
	}
}

// InstallGlobalLogCapture tees both Go stdlib log and embedded frp logger into buf
// while preserving normal console/journalctl output.
func InstallGlobalLogCapture(buf *NodeLogBuffer) {
	if buf == nil {
		return
	}
	log.SetOutput(io.MultiWriter(os.Stderr, buf))
	frplog.Logger = frplog.Logger.WithOptions(
		goliblog.WithOutput(
			goliblog.NewConsoleWriter(
				goliblog.ConsoleConfig{Colorful: false},
				io.MultiWriter(os.Stdout, buf),
			),
		),
	)
}

func (b *NodeLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	b.partial.Write(p)
	for {
		line, err := b.partial.ReadString('\n')
		if err != nil {
			// Put unfinished fragment back
			b.partial.WriteString(line)
			break
		}
		b.appendLocked(strings.TrimRight(line, "\r\n"))
	}
	return len(p), nil
}

func (b *NodeLogBuffer) Append(level, msg string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.pushLocked(protocol.NodeLogEntry{
		TS:      now.Unix(),
		Time:    now.Format("15:04:05"),
		Level:   level,
		Message: trimLogLine(msg),
	})
}

func (b *NodeLogBuffer) appendLocked(raw string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return
	}
	level := detectLogLevel(raw)
	now := time.Now()
	b.pushLocked(protocol.NodeLogEntry{
		TS:      now.Unix(),
		Time:    now.Format("15:04:05"),
		Level:   level,
		Message: trimLogLine(raw),
	})
}

func (b *NodeLogBuffer) pushLocked(entry protocol.NodeLogEntry) {
	if len(b.entries) >= b.max {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = entry
	} else {
		b.entries = append(b.entries, entry)
	}
}

func (b *NodeLogBuffer) Tail(limit int) []protocol.NodeLogEntry {
	b.mu.Lock()
	defer b.mu.Unlock()

	if limit <= 0 || limit > b.max {
		limit = 200
	}
	n := len(b.entries)
	if n == 0 {
		return []protocol.NodeLogEntry{}
	}
	start := 0
	if n > limit {
		start = n - limit
	}
	out := make([]protocol.NodeLogEntry, n-start)
	copy(out, b.entries[start:])
	return out
}

func detectLogLevel(line string) string {
	lower := strings.ToLower(line)
	switch {
	case strings.Contains(line, "[E]") ||
		strings.Contains(lower, " failed:") ||
		strings.Contains(lower, " error:") ||
		strings.Contains(lower, "address already in use"):
		return "error"
	case strings.Contains(line, "[W]") ||
		strings.Contains(lower, "warn") ||
		strings.Contains(lower, "reconnecting"):
		return "warn"
	default:
		return "info"
	}
}

func trimLogLine(s string) string {
	const maxLen = 1024
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
