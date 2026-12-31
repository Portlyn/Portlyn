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

// waitForWake wakes the first machine that can be woken and asks the visitor to
// wait. It is false when nothing here sleeps.
func (m *Manager) waitForWake(w http.ResponseWriter, r *http.Request, route Route, sent bool) bool {
	index := slices.IndexFunc(route.Targets, func(target RouteTarget) bool { return target.MAC != "" })
	if index < 0 {
		return false
	}
	target := route.Targets[index]
	waker, waiting := m.wakes.visit(target.ID, time.Now())
	if waker != nil {
		ctx := context.WithoutCancel(r.Context())
		go func() {
			ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			if err := waker(ctx, route.Service, target.ServiceTarget); err != nil && m.logger != nil {
				m.logger.Warn("machine could not be woken", "service_id", route.ServiceID, "target_id", target.ID, "error", err)
			}
		}()
	}
	if sent {
		return false
	}
	header := w.Header()
	if !waiting {
		if route.Standby.WhenDown {
			return false
		}
		header.Set("Retry-After", strconv.Itoa(int(wakePause.Seconds())))
		refuse(w, r, http.StatusServiceUnavailable, "target_asleep", "the machine did not wake up", visitorPage{Title: route.ServiceName + " did not wake up", Text: "Try again in a few minutes.", Retry: true})
		return true
	}
	page := visitorPage{Title: "Waking up " + route.ServiceName, Text: "It opens here as soon as it answers.", Retry: true}
	if r.Method == http.MethodGet {
		page.Retry, page.Reload, page.Waiting = false, int(wakeRefresh.Seconds()), true
	}
	header.Set("Retry-After", strconv.Itoa(int(wakeRefresh.Seconds())))
	refuse(w, r, http.StatusServiceUnavailable, "target_waking", "the machine is waking up, try again shortly", page)
	return true
}
