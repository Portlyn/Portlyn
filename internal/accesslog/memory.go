package accesslog

import (
	"context"
	"slices"
	"sync"
	"time"
)

const memoryDay = "memory"

// memory holds the latest requests where there is no place for files.
type memory struct {
	mu      sync.RWMutex
	entries []Entry
	total   int64
	changed chan struct{}
}

func newMemory(capacity int) *memory {
	if capacity <= 0 {
		capacity = 2000
	}
	return &memory{entries: make([]Entry, capacity), changed: make(chan struct{})}
}

func (m *memory) add(entry Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries[m.total%int64(len(m.entries))] = entry
	m.total++
	close(m.changed)
	m.changed = make(chan struct{})
}

func (m *memory) end() Cursor {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return Cursor{segment{day: memoryDay}, m.total}
}

func (m *memory) scan(ctx context.Context, f Filter, span span, _ *budget, visit func(Entry, Cursor) bool) (*Cursor, time.Time, error) {
	// Whoever reads may be slow, and requests must not wait for that.
	m.mu.RLock()
	entries, total := slices.Clone(m.entries), m.total
	m.mu.RUnlock()
	from, to := max(0, total-int64(len(entries))), total
	if span.before != nil && span.before.day == memoryDay {
		to = min(to, span.before.at)
	}
	if span.after != nil && span.after.day == memoryDay {
		from = max(from, span.after.at)
	}
	var reached time.Time
	for at := to - 1; at >= from && ctx.Err() == nil; at-- {
		entry := entries[at%int64(len(entries))]
		reached = entry.Time
		place := Cursor{segment{day: memoryDay}, at}
		if f.matches(entry) && !visit(entry, place) {
			return &place, reached, nil
		}
	}
	return nil, reached, ctx.Err()
}
