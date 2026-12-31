package proxy

import (
	"net"
	"net/url"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// failureHolds is how long a failed target is avoided when no check says that
	// it is back.
	failureHolds = 2 * time.Minute
	// checkHolds covers the longest pause between two checks.
	checkHolds = 20 * time.Minute
)

// TargetCheck is what the monitoring found out about a target.
type TargetCheck struct {
	OK        bool
	CheckedAt time.Time
}

// targetBook knows which targets answer, from the checks of the monitoring and
// from the requests that went through here.
type targetBook struct {
	mu       sync.RWMutex
	checks   map[uint]TargetCheck
	failures map[uint]time.Time
	turn     atomic.Uint64
}

func newTargetBook() *targetBook {
	return &targetBook{failures: map[uint]time.Time{}}
}

// SetTargetChecks replaces what is known from the monitoring.
func (m *Manager) SetTargetChecks(checks map[uint]TargetCheck) {
	m.targets.mu.Lock()
	defer m.targets.mu.Unlock()
	m.targets.checks = checks
}

func (b *targetBook) failed(id uint, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures[id] = now
}

func (b *targetBook) answered(id uint) {
	b.mu.RLock()
	_, known := b.failures[id]
	b.mu.RUnlock()
	if !known {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.failures, id)
}

// rank is 0 for a target that answers, 1 for one that failed its check and 2 for
// one that failed a request. Nothing from before the last change counts.
func (b *targetBook) rank(id uint, changed *time.Time, now time.Time) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	current := func(at time.Time, holds time.Duration) bool {
		return !at.IsZero() && now.Sub(at) < holds && (changed == nil || at.After(*changed))
	}
	check, failure := b.checks[id], b.failures[id]
	checked := current(check.CheckedAt, checkHolds)
	if current(failure, failureHolds) && !(checked && check.OK && check.CheckedAt.After(failure)) {
		return 2
	}
	if checked && !check.OK {
		return 1
	}
	return 0
}

func dialAddress(raw string) (string, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return "", false
	}
	port := parsed.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[parsed.Scheme]
	}
	return net.JoinHostPort(parsed.Hostname(), port), port != ""
}
