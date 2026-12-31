// Package lockdown closes everything public at once. Only people with an
// account get in until it ends.
package lockdown

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"portlyn/internal/domain"
)

const refreshInterval = 2 * time.Second

type Store interface {
	Get(ctx context.Context) (domain.Lockdown, error)
	Set(ctx context.Context, active bool, by string) (domain.Lockdown, bool, error)
}

// Switch follows the state in the database, so every hub and the command line
// can turn it. A nil Switch is off.
type Switch struct {
	store  Store
	logger *slog.Logger

	// turning keeps an answer that was read before a change from undoing it.
	turning   sync.Mutex
	mu        sync.RWMutex
	state     domain.Lockdown
	open      context.Context
	close     context.CancelFunc
	listeners []func(context.Context)
}

// New reads the state once. A hub that cannot must not start as if it was open.
func New(ctx context.Context, store Store, logger *slog.Logger) (*Switch, error) {
	s := &Switch{store: store, logger: logger}
	s.open, s.close = context.WithCancel(context.Background())
	return s, s.Refresh(ctx)
}

func (s *Switch) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(refreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := s.Refresh(ctx); err != nil && ctx.Err() == nil {
					s.logger.Warn("lockdown: reading the state failed", "error", err)
				}
			}
		}
	}()
}

// OnChange is meant for the start of the hub, before the switch is in use.
func (s *Switch) OnChange(listener func(context.Context)) {
	s.listeners = append(s.listeners, listener)
}

func (s *Switch) State() domain.Lockdown {
	if s == nil {
		return domain.Lockdown{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

// Closes tells whether an entry is closed to visitors without an account.
func (s *Switch) Closes(staysOpen bool) bool {
	return !staysOpen && s.State().Active
}

func (s *Switch) Set(ctx context.Context, active bool, by string) (state domain.Lockdown, changed bool, err error) {
	s.turning.Lock()
	defer s.turning.Unlock()
	state, changed, err = s.store.Set(ctx, active, by)
	if err == nil {
		s.apply(ctx, state)
	}
	return state, changed, err
}

func (s *Switch) Refresh(ctx context.Context) error {
	s.turning.Lock()
	defer s.turning.Unlock()
	state, err := s.store.Get(ctx)
	if err == nil {
		s.apply(ctx, state)
	}
	return err
}

func (s *Switch) apply(ctx context.Context, state domain.Lockdown) {
	s.mu.Lock()
	turned := state.Active != s.state.Active
	s.state = state
	if turned && state.Active {
		s.close()
	} else if turned {
		s.open, s.close = context.WithCancel(context.Background())
	}
	s.mu.Unlock()
	if !turned {
		return
	}
	s.logger.Info("lockdown changed", "active", state.Active, "changed_by", state.ChangedBy)
	for _, listener := range s.listeners {
		listener(context.WithoutCancel(ctx))
	}
}

// WhileOpen ends with the next lockdown. Downloads and WebSockets of visitors
// without an account would otherwise go on for hours.
func (s *Switch) WhileOpen(parent context.Context) (context.Context, context.CancelFunc) {
	if s == nil {
		return parent, func() {}
	}
	s.mu.RLock()
	open := s.open
	s.mu.RUnlock()
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(open, cancel)
	return ctx, func() { stop(); cancel() }
}

// AuditAction names a change in the audit log.
func AuditAction(active bool) string {
	if active {
		return "lockdown_started"
	}
	return "lockdown_ended"
}

// OpenPorts leaves out the ports that a lockdown closes.
func (s *Switch) OpenPorts(items []domain.PortForward) []domain.PortForward {
	return slices.DeleteFunc(items, func(item domain.PortForward) bool { return s.Closes(item.StaysOpen) })
}
