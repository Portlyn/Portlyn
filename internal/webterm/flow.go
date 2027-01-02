package webterm

import (
	"context"
	"sync"
	"time"
)

const (
	flowWindow = 512 << 10
	// flowPatience ends the wait when a full input keeps the page from
	// reporting what it has shown.
	flowPatience = 2 * time.Second
)

// flow holds output back until the page has shown the rest. Browsers buffer
// without end, and Ctrl+C would only work after all of it was drawn.
type flow struct {
	mu      sync.Mutex
	pending int
	shown   chan struct{}
}

func newFlow() *flow { return &flow{shown: make(chan struct{}, 1)} }

func (f *flow) sent(ctx context.Context, bytes int) {
	f.mu.Lock()
	f.pending += bytes
	f.mu.Unlock()
	timeout := time.NewTimer(flowPatience)
	defer timeout.Stop()
	for {
		f.mu.Lock()
		full := f.pending > flowWindow
		f.mu.Unlock()
		if !full {
			return
		}
		select {
		case <-f.shown:
		case <-timeout.C:
			f.mu.Lock()
			f.pending = 0
			f.mu.Unlock()
			return
		case <-ctx.Done():
			return
		}
	}
}

func (f *flow) acknowledge(bytes int) {
	f.mu.Lock()
	f.pending = max(f.pending-max(bytes, 0), 0)
	f.mu.Unlock()
	select {
	case f.shown <- struct{}{}:
	default:
	}
}
