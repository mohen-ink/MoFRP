package client

import (
	"fmt"
	"log"
	"sync"
	"time"
)

type LogEntry struct {
	TS      int64  `json:"ts"`
	Time    string `json:"time"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

// LogBuffer keeps a bounded in-memory log ring buffer and broadcasts new entries to subscribers.
type LogBuffer struct {
	mu      sync.RWMutex
	entries []LogEntry
	max     int
	subs    map[chan LogEntry]struct{}
}

func NewLogBuffer(max int) *LogBuffer {
	if max <= 0 {
		max = 300
	}
	return &LogBuffer{
		entries: make([]LogEntry, 0, max),
		max:     max,
		subs:    make(map[chan LogEntry]struct{}),
	}
}

func (b *LogBuffer) Append(level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	now := time.Now()
	entry := LogEntry{
		TS:      now.Unix(),
		Time:    now.Format("15:04:05"),
		Level:   level,
		Message: msg,
	}
	log.Printf("[client][%s] %s", level, msg)

	b.mu.Lock()
	if len(b.entries) >= b.max {
		copy(b.entries, b.entries[1:])
		b.entries[len(b.entries)-1] = entry
	} else {
		b.entries = append(b.entries, entry)
	}
	subs := make([]chan LogEntry, 0, len(b.subs))
	for ch := range b.subs {
		subs = append(subs, ch)
	}
	b.mu.Unlock()

	for _, ch := range subs {
		select {
		case ch <- entry:
		default:
		}
	}
}

func (b *LogBuffer) Snapshot() []LogEntry {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]LogEntry, len(b.entries))
	copy(out, b.entries)
	return out
}

func (b *LogBuffer) Subscribe() chan LogEntry {
	ch := make(chan LogEntry, 64)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *LogBuffer) Unsubscribe(ch chan LogEntry) {
	b.mu.Lock()
	delete(b.subs, ch)
	b.mu.Unlock()
	close(ch)
}
