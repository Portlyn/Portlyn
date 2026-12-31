package proxy

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const accountCheckInterval = 15 * time.Second

// connections remembers what users have open. A WebSocket or a stream can last
// for days, it has to end together with the account.
type connections struct {
	mu   sync.Mutex
	open map[uint]map[*context.CancelFunc]struct{}
}

func (c *connections) track(r *http.Request, user *domain.User) (*http.Request, func()) {
	if user == nil || user.ID == 0 {
		return r, func() {}
	}
	ctx, cancel := context.WithCancel(r.Context())
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open == nil {
		c.open = make(map[uint]map[*context.CancelFunc]struct{})
	}
	if c.open[user.ID] == nil {
		c.open[user.ID] = make(map[*context.CancelFunc]struct{})
	}
	c.open[user.ID][&cancel] = struct{}{}
	return r.WithContext(ctx), func() {
		cancel()
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.open[user.ID], &cancel)
		if len(c.open[user.ID]) == 0 {
			delete(c.open, user.ID)
		}
	}
}

func (c *connections) users() []uint {
	c.mu.Lock()
	defer c.mu.Unlock()
	ids := make([]uint, 0, len(c.open))
	for id := range c.open {
		ids = append(ids, id)
	}
	return ids
}

func (c *connections) end(userID uint) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for cancel := range c.open[userID] {
		(*cancel)()
	}
}

// EndConnections closes everything a user has open on this hub.
func (m *Manager) EndConnections(userID uint) {
	if m != nil {
		m.connections.end(userID)
	}
}

// watchAccounts does the same for accounts that were closed on another hub.
func (m *Manager) watchAccounts(ctx context.Context) {
	ticker := time.NewTicker(accountCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.endClosedAccounts(ctx)
		}
	}
}

func (m *Manager) endClosedAccounts(ctx context.Context) {
	for _, id := range m.connections.users() {
		user, err := m.auth.GetUser(ctx, id)
		if errors.Is(err, store.ErrNotFound) || (err == nil && !user.Active) {
			m.connections.end(id)
		}
	}
}
