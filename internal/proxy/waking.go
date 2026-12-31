package proxy

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"portlyn/internal/domain"
)

const (
	wakeLimit   = 5 * time.Minute
	wakePause   = time.Minute
	wakeRefresh = 5 * time.Second
	// wakeForgotten is when nobody waits any more, so that the next visitor gets
	// the full time again.
	wakeForgotten = 30 * time.Second
)

// Waker sends the wake-up packet. It makes sure itself that there is not more
// than one per minute and target.
type Waker func(ctx context.Context, service domain.Service, target domain.ServiceTarget) error

type wakeWait struct {
	started time.Time
	visited time.Time
	asked   time.Time
}

type wakeBook struct {
	mu    sync.Mutex
	waker Waker
	waits map[uint]*wakeWait
}

func (m *Manager) SetWaker(waker Waker) {
	m.wakes.mu.Lock()
	defer m.wakes.mu.Unlock()
	m.wakes.waker = waker
}

// visit tells whether waiting still makes sense and whether to send a packet.
func (b *wakeBook) visit(id uint, now time.Time) (waker Waker, waiting bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.waker == nil {
		return nil, false
	}
	wait := b.waits[id]
	if wait == nil || now.Sub(wait.visited) > wakeForgotten {
		wait = &wakeWait{started: now}
		if b.waits == nil {
			b.waits = map[uint]*wakeWait{}
		}
		b.waits[id] = wait
	}
	if now.Sub(wait.started) > wakeLimit {
		return nil, false
	}
	wait.visited = now
	if now.Sub(wait.asked) < wakePause {
		return nil, true
	}
	wait.asked = now
	return b.waker, true
}

// wakeSleeper wakes the first machine that can be woken. found is false when
// nothing here sleeps, waiting when it takes too long already.
func (m *Manager) wakeSleeper(ctx context.Context, service domain.Service, targets []domain.ServiceTarget) (found, waiting bool) {
	index := slices.IndexFunc(targets, func(target domain.ServiceTarget) bool { return target.MAC != "" })
	if index < 0 {
		return false, false
	}
	target := targets[index]
	waker, waiting := m.wakes.visit(target.ID, time.Now())
	if waker != nil {
		ctx := context.WithoutCancel(ctx)
		go func() {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			if err := waker(ctx, service, target); err != nil && m.logger != nil {
				m.logger.Warn("machine could not be woken", "service_id", service.ID, "target_id", target.ID, "error", err)
			}
		}()
	}
	return true, waiting
}

// waitForWake asks the visitor to wait for a machine that wakes up.
func (m *Manager) waitForWake(w http.ResponseWriter, r *http.Request, route Route, sent bool) bool {
	targets := make([]domain.ServiceTarget, 0, len(route.Targets))
	for _, target := range route.Targets {
		targets = append(targets, target.ServiceTarget)
	}
	found, waiting := m.wakeSleeper(r.Context(), route.Service, targets)
	if !found || sent {
		return false
	}
	header := w.Header()
	if !waiting {
		if route.Standby.WhenDown {
			return false
		}
		header.Set("Retry-After", strconv.Itoa(int(wakePause.Seconds())))
		refuse(w, r, http.StatusServiceUnavailable, "target_asleep", "the machine did not wake up", visitorPage{Title: say("page.stillAsleep", "service", route.ServiceName), Text: say("page.retryLater"), Retry: true})
		return true
	}
	page := visitorPage{Title: say("page.waking", "service", route.ServiceName), Text: say("page.opensWhenAwake"), Retry: true}
	if r.Method == http.MethodGet {
		page.Retry, page.Reload, page.Waiting = false, int(wakeRefresh.Seconds()), true
	}
	header.Set("Retry-After", strconv.Itoa(int(wakeRefresh.Seconds())))
	refuse(w, r, http.StatusServiceUnavailable, "target_waking", "the machine is waking up, try again shortly", page)
	return true
}
