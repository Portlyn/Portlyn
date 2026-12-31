package proxy

import (
	"context"
	"net/http"
	"strconv"
	"sync"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// visitCheckInterval is how long a running download or WebSocket survives the
// end of its visit. New requests are refused at once.
const visitCheckInterval = 2 * time.Second

// visitTracker knows the open requests of every visit.
type visitTracker struct {
	// accounts remembers visits with an account for as long as they need no update.
	accounts *ttlLRU[string, string]
	mu       sync.Mutex
	open     map[string]map[*http.Request]context.CancelFunc
}

func newVisitTracker() *visitTracker {
	return &visitTracker{
		accounts: newTTLLRU[string, string](4096, store.VisitSeenInterval),
		open:     map[string]map[*http.Request]context.CancelFunc{},
	}
}

// follow ties a request to its visit, so that both end together.
func (t *visitTracker) follow(id string, r *http.Request) (*http.Request, func()) {
	ctx, cancel := context.WithCancel(r.Context())
	tied := r.WithContext(ctx)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open[id] == nil {
		t.open[id] = map[*http.Request]context.CancelFunc{}
	}
	t.open[id][tied] = cancel
	return tied, func() {
		cancel()
		t.mu.Lock()
		defer t.mu.Unlock()
		delete(t.open[id], tied)
		if len(t.open[id]) == 0 {
			delete(t.open, id)
		}
	}
}

func (t *visitTracker) ids() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	ids := make([]string, 0, len(t.open))
	for id := range t.open {
		ids = append(ids, id)
	}
	return ids
}

func (t *visitTracker) cut(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, cancel := range t.open[id] {
		cancel()
	}
}

func (m *Manager) cutEndedVisits(ctx context.Context) {
	ids := m.visits.ids()
	if len(ids) == 0 {
		return
	}
	remaining, err := m.auth.RemainingVisits(ctx, ids)
	if err != nil {
		if m.logger != nil && ctx.Err() == nil {
			m.logger.Warn("open visits could not be checked", "error", err)
		}
		return
	}
	lasting := make(map[string]bool, len(remaining))
	for _, id := range remaining {
		lasting[id] = true
	}
	for _, id := range ids {
		if !lasting[id] {
			m.visits.cut(id)
		}
	}
}

func (m *Manager) watchVisits(ctx context.Context) {
	ticker := time.NewTicker(visitCheckInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.cutEndedVisits(ctx)
		}
	}
}

func (m *Manager) visitor(r *http.Request) auth.Visitor {
	address := m.authoritativeClientIP(r)
	return auth.Visitor{
		RequestMetadata: auth.RequestMetadata{RemoteAddr: address, UserAgent: r.UserAgent()},
		Country:         m.placeOf(address).Country,
	}
}

// followVisit takes a request that was let in. It has to see the cookies.
func (m *Manager) followVisit(r *http.Request, route Route, user *domain.User, sharedLink bool) (*http.Request, func()) {
	id := ""
	method := normalizedAccessMethod(route.EffectiveMethod)
	if sharedLink || method == domain.AccessMethodPIN || method == domain.AccessMethodEmailCode {
		if claims, err := m.auth.RouteAccessCookieClaims(r, route.ServiceID); err == nil {
			id = claims.VisitID
		}
	} else if user != nil {
		id = m.accountVisit(r, route, user)
	}
	if id == "" {
		return r, func() {}
	}
	return m.visits.follow(id, r)
}

func (m *Manager) accountVisit(r *http.Request, route Route, user *domain.User) string {
	cookie, err := r.Cookie(auth.SessionCookieName)
	if err != nil {
		return ""
	}
	key := strconv.FormatUint(uint64(route.ServiceID), 10) + " " + cookie.Value
	if id, known := m.visits.accounts.Get(key); known {
		return id
	}
	id, err := m.auth.SeeAccount(r.Context(), cookie.Value, normalizeHost(r.Host), route.ServiceID, user, m.visitor(r))
	if err != nil {
		if m.logger != nil {
			m.logger.Warn("a visit could not be stored", "service_id", route.ServiceID, "error", err)
		}
		return ""
	}
	m.visits.accounts.Add(key, id)
	return id
}
