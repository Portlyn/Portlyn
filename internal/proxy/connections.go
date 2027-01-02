package proxy

import (
	"context"
	"net/http"
	"sync"

	"portlyn/internal/access"
	"portlyn/internal/domain"
)

// connections remembers every request that was let in for as long as it runs. A
// WebSocket or a download can last for days, it has to end when its visitor
// would not get in any more.
type connections struct {
	mu   sync.Mutex
	open map[*openRequest]struct{}
}

// openRequest is what the visitor brought along, before the credentials were
// taken out for the app.
type openRequest struct {
	request   *http.Request
	path      string
	key       sentKey
	serviceID uint
	userID    uint
	terminal  bool
	end       context.CancelFunc
}

func (c *connections) track(r *http.Request, route Route, key sentKey, path string, user *domain.User) (*http.Request, func()) {
	ctx, cancel := context.WithCancel(r.Context())
	item := &openRequest{request: r.Clone(r.Context()), path: path, key: key, serviceID: route.ServiceID, terminal: route.Service.IsTerminal(), end: cancel}
	if user != nil {
		item.userID = user.ID
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.open == nil {
		c.open = make(map[*openRequest]struct{})
	}
	c.open[item] = struct{}{}
	return r.WithContext(ctx), func() {
		cancel()
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.open, item)
	}
}

func (c *connections) all() []*openRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	items := make([]*openRequest, 0, len(c.open))
	for item := range c.open {
		items = append(items, item)
	}
	return items
}

// EndConnections closes everything a user has open on this hub.
func (m *Manager) EndConnections(userID uint) {
	if m == nil {
		return
	}
	for _, item := range m.connections.all() {
		if item.userID == userID && userID != 0 {
			item.end()
		}
	}
}

// endRefused asks for every open request what was asked when it came in, with
// the settings of now. Terminals do that by themselves.
func (m *Manager) endRefused(ctx context.Context) {
	for _, item := range m.connections.all() {
		if !item.terminal && item.request.Context().Err() == nil && !m.stillIn(ctx, item) {
			item.end()
		}
	}
}

func (m *Manager) stillIn(ctx context.Context, item *openRequest) bool {
	r := withDeviceOfNow(ctx, item.request)
	route, found, err := m.findRoute(ctx, normalizeHost(r.Host), item.path)
	if err != nil {
		return true
	}
	if !found || route.ServiceID != item.serviceID {
		return false
	}
	gate := m.judgeOpen(r, route, item.path, requestMethods(r))
	if gate.Refused != "" {
		return false
	}
	route.Terms = gate.Terms
	decision := route.Terms.Decide(m.proofsOfOpen(r, route, item.key, item.path))
	who := decision.Person.User
	return decision.Allowed() && (who == nil || item.userID == 0 || who.ID == item.userID)
}

// proofsOfOpen reads the same proofs as letIn, but answers nobody and counts no
// wrong keys.
func (m *Manager) proofsOfOpen(r *http.Request, route Route, key sentKey, path string) access.Proofs {
	return access.Proofs{
		Certificate: func() access.Certificate {
			result := m.clientCertOf(r)
			return access.Certificate{Valid: result.Reason == "", Person: access.Person{User: result.User, GroupIDs: result.GroupIDs}}
		},
		Key: func() access.KeyAnswer {
			if key.value != "" {
				item, err := m.auth.ServiceKeyOf(r.Context(), key.value, route.ServiceID)
				if err == nil && keyRefusalFor(*item, r, key, path) == nil {
					return access.KeyOpens
				}
			}
			return access.NoKey
		},
		Link:    func() bool { return m.openedBySharedLink(r, route) },
		Entered: func() bool { return m.enteredBefore(r, route) },
		Account: func() (access.Person, bool) {
			person, _, ok := m.personOf(r)
			return person, ok
		},
		Device: func() (access.Person, bool) { return m.personOfDevice(r) },
	}
}
