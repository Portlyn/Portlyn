// Package monitor watches services, nodes and certificates, keeps the history
// of services and tells people when something stops working.
package monitor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"time"

	"portlyn/internal/domain"
)

const (
	interval  = 30 * time.Second
	lease     = 3 * interval
	leaseName = "portlyn:monitor"
	// KeepUptime is how far the history of a service goes back.
	KeepUptime = 90 * 24 * time.Hour
)

// Check is the state of one thing right now.
type Check struct {
	Kind string
	ID   uint
	Name string
	OK   bool
	// Reason is short and stable, Detail is for people.
	Reason  string
	Detail  string
	Latency time.Duration
	// Node is set for services behind a node. While that is offline, only the
	// node is reported.
	Node uint
	// Settling is set right after a change, when a failure means nothing yet.
	Settling bool
	// Kept was not due in this round, what is known about it stays.
	Kept bool
	// Service and ServiceID say what a single target belongs to.
	Service   string
	ServiceID uint
}

// Event is something people want to hear about.
type Event struct {
	Check
	Since time.Time
	Until time.Time
}

type Store interface {
	States(ctx context.Context) ([]domain.MonitorState, error)
	SaveRound(ctx context.Context, states []domain.MonitorState, hours []domain.UptimeHour, gone []uint) error
	DropUptimeBefore(ctx context.Context, before time.Time) error
	Lead(ctx context.Context, name, owner string, lease time.Duration) (bool, error)
}

type Options struct {
	Store  Store
	Checks func(ctx context.Context) ([]Check, error)
	// Tell gets everything that changed in one round at once.
	Tell   func(ctx context.Context, events []Event)
	Logger *slog.Logger
	Now    func() time.Time
}

type Monitor struct {
	opts    Options
	owner   string
	cleaned time.Time
}

func New(opts Options) *Monitor {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	id := make([]byte, 12)
	_, _ = rand.Read(id)
	return &Monitor{opts: opts, owner: hex.EncodeToString(id)}
}

func (m *Monitor) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := m.Round(ctx); err != nil && ctx.Err() == nil {
				m.opts.Logger.Warn("checking services and nodes failed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

type target struct {
	kind string
	id   uint
}

// Round checks everything once, unless another hub does.
func (m *Monitor) Round(ctx context.Context) error {
	leads, err := m.opts.Store.Lead(ctx, leaseName, m.owner, lease)
	if err != nil || !leads {
		return err
	}
	saved, err := m.opts.Store.States(ctx)
	if err != nil {
		return err
	}
	checks, err := m.opts.Checks(ctx)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	now := m.opts.Now().UTC()
	known := make(map[target]domain.MonitorState, len(saved))
	for _, state := range saved {
		known[target{state.Kind, state.TargetID}] = state
	}
	offline := make(map[uint]bool)
	for _, check := range checks {
		if check.Kind == domain.MonitorKindNode && !check.OK {
			offline[check.ID] = true
		}
	}

	var (
		states = make([]domain.MonitorState, 0, len(checks))
		hours  []domain.UptimeHour
		events []Event
	)
	for _, check := range checks {
		key := target{check.Kind, check.ID}
		state, seen := known[key]
		delete(known, key)
		if check.Kept {
			continue
		}
		if !seen {
			state = domain.MonitorState{Kind: check.Kind, TargetID: check.ID, OK: true, Since: now}
		}
		next, event := advance(state, check, now, offline[check.Node] && check.Node != 0)
		states = append(states, next)
		if event != nil {
			events = append(events, *event)
		}
		if check.Kind == domain.MonitorKindService && !check.Settling {
			hour := domain.UptimeHour{ServiceID: check.ID, Hour: now.Unix() / 3600, Checks: 1, LatencyMs: check.Latency.Milliseconds()}
			if !check.OK {
				hour.Failures, hour.LatencyMs = 1, 0
			}
			hours = append(hours, hour)
		}
	}
	gone := make([]uint, 0, len(known))
	for _, state := range known {
		gone = append(gone, state.ID)
	}
	if err := m.opts.Store.SaveRound(ctx, states, hours, gone); err != nil {
		return err
	}
	if len(events) > 0 && m.opts.Tell != nil {
		m.opts.Tell(ctx, events)
	}
	if now.Sub(m.cleaned) > 24*time.Hour {
		m.cleaned = now
		return m.opts.Store.DropUptimeBefore(ctx, now.Add(-KeepUptime))
	}
	return nil
}

// failuresUntilDown keeps a single lost packet from waking people up. Nodes and
// certificates have waited long enough before they count as failed.
func failuresUntilDown(kind string) int {
	if kind == domain.MonitorKindService || kind == domain.MonitorKindTarget {
		return 2
	}
	return 1
}

func advance(state domain.MonitorState, check Check, now time.Time, nodeOffline bool) (domain.MonitorState, *Event) {
	replaced := check.Kind == domain.MonitorKindUpdate && state.Down && check.Detail != state.Detail
	wasOK := state.OK
	state.OK, state.Reason, state.Detail, state.CheckedAt = check.OK, check.Reason, check.Detail, now

	if check.OK {
		event := Event{Check: check, Since: state.Since, Until: now}
		wasDown := state.Down
		if !wasOK || wasDown {
			state.Since = now
		}
		state.Failures, state.Down = 0, false
		if wasDown {
			return state, &event
		}
		return state, nil
	}

	if wasOK {
		state.Since, state.Failures = now, 0
	}
	if check.Settling || nodeOffline {
		state.Failures = 0
		return state, nil
	}
	state.Failures++
	if state.Down && !replaced || state.Failures < failuresUntilDown(check.Kind) {
		return state, nil
	}
	state.Down = true
	return state, &Event{Check: check, Since: state.Since}
}
