package proxy

import (
	"context"
	"time"

	"portlyn/internal/store"
)

const (
	changeCheckInterval = time.Second
	// openCheckInterval is for what ends by itself, such as opening hours, keys
	// and certificates.
	openCheckInterval = 30 * time.Second
)

// ChangeSource tells whether anything about services, people or their access was
// saved, by this hub or by another one.
type ChangeSource interface {
	Stamp(ctx context.Context) (store.ChangeStamp, error)
}

// OnChange is meant for the start of the hub.
func (m *Manager) OnChange(listener func(context.Context)) {
	m.changeListeners = append(m.changeListeners, listener)
}

type changeWatch struct {
	stamp  store.ChangeStamp
	again  bool
	failed bool
	// full is true as long as the shared cache may hold old settings.
	full    bool
	checked time.Time
}

func (m *Manager) watchChanges(ctx context.Context) {
	ticker := time.NewTicker(changeCheckInterval)
	defer ticker.Stop()
	watch := changeWatch{checked: time.Now()}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.followChanges(ctx, &watch)
		}
	}
}

// followChanges looks once more a moment after a change. A request that was
// just being answered can have put old settings back into a cache.
func (m *Manager) followChanges(ctx context.Context, watch *changeWatch) {
	stamp, err := m.changes.Stamp(ctx)
	if err != nil {
		if !watch.failed && m.logger != nil && ctx.Err() == nil {
			m.logger.Warn("changes of other hubs could not be read", "error", err)
		}
		watch.failed = true
		return
	}
	watch.failed = false
	changed := stamp != watch.stamp
	if changed || watch.again {
		watch.full = !m.forgetSettings(ctx)
	} else if watch.full && m.cache.InvalidateAll(ctx) == nil {
		m.localCache.Purge()
		watch.full = false
	}
	if changed || watch.again || time.Since(watch.checked) >= openCheckInterval {
		m.endRefused(ctx)
		watch.checked = time.Now()
	}
	watch.stamp, watch.again = stamp, changed
}

func (m *Manager) forgetSettings(ctx context.Context) (emptied bool) {
	emptied = true
	if m.cache != nil {
		if err := m.cache.InvalidateAll(ctx); err != nil {
			emptied = false
			m.sharedCacheFailed(err)
		}
	}
	m.localCache.Purge()
	m.auth.InvalidateAll()
	for _, listener := range m.changeListeners {
		listener(ctx)
	}
	return emptied
}

// sharedCacheFailed only logs. The change is saved, and followChanges empties
// the cache as soon as it answers again.
func (m *Manager) sharedCacheFailed(err error) {
	if m.logger != nil {
		m.logger.Warn("shared route cache could not be emptied", "error", err)
	}
}
