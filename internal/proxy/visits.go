package proxy

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"portlyn/internal/access"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// visitCheckInterval is how long a running download or WebSocket survives the
// end of its visit. New requests are refused at once.
const visitCheckInterval = 2 * time.Second

// visitTracker knows the open requests of every visit.
type visitTracker struct {
	// accounts remembers visits that are not in a cookie for as long as they need no update.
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
func (m *Manager) followVisit(r *http.Request, route Route, user *domain.User, way string) (*http.Request, func()) {
	id := ""
	switch way {
	case access.WayLink, access.WayPIN, access.WayCode:
		if claims, err := m.auth.RouteAccessCookieClaims(r, route.ServiceID); err == nil {
			id = claims.VisitID
		}
	case access.WayAccount:
		if cookie, err := r.Cookie(auth.SessionCookieName); err == nil {
			id = m.seen(route, cookie.Value, func() (string, error) {
				return m.auth.SeeAccount(r.Context(), cookie.Value, normalizeHost(r.Host), route.ServiceID, user, m.visitor(r))
			})
		}
	default:
		if source := sourceOf(r, route, way); source.ID != 0 {
			id = m.seen(route, visitKey(source, user), func() (string, error) {
				return m.auth.SeeSource(r.Context(), source, route.ServiceID, user, m.visitor(r))
			})
		}
	}
	if id == "" {
		return r, func() {}
	}
	return m.visits.follow(id, r)
}

// sourceOf is empty for whoever needs nothing to get in.
func sourceOf(r *http.Request, route Route, way string) auth.VisitSource {
	switch way {
	case access.WayDevice:
		if device, _ := deviceOf(r); device != nil {
			return auth.VisitSource{Method: domain.VisitMethodDevice, ID: device.ID, Name: device.Name}
		}
	case access.WayKey:
		if route.OpenedByKey != nil {
			return auth.VisitSource{Method: domain.VisitMethodKey, ID: route.OpenedByKey.ID, Name: route.OpenedByKey.Name}
		}
	case access.WayCertificate:
		if item := knownClientCert(r); item != nil {
			return auth.VisitSource{Method: domain.VisitMethodCertificate, ID: item.ID, Name: item.Name}
		}
	}
	return auth.VisitSource{}
}

func visitKey(source auth.VisitSource, user *domain.User) string {
	person := uint(0)
	if user != nil {
		person = user.ID
	}
	return fmt.Sprintf("%s %d %d", source.Method, source.ID, person)
}

// seen writes a visit now and then only, not for every request.
func (m *Manager) seen(route Route, who string, write func() (string, error)) string {
	key := strconv.FormatUint(uint64(route.ServiceID), 10) + " " + who
	if id, known := m.visits.accounts.Get(key); known {
		return id
	}
	id, err := write()
	if err != nil {
		if m.logger != nil {
			m.logger.Warn("a visit could not be stored", "service_id", route.ServiceID, "error", err)
		}
		return ""
	}
	m.visits.accounts.Add(key, id)
	return id
}
