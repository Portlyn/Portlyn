package proxy

import (
	"net/http"
	"net/netip"
	"sync"
	"time"

	"portlyn/internal/geoip"
)

const (
	hiddenMinRequests = 20
	hiddenMinShare    = 0.9
	// hiddenMinPrograms is more than one person at home uses.
	hiddenMinPrograms  = 5
	hiddenMaxAddresses = 64
)

// hiddenVisitors notices when everybody seems to come from one private address.
// Something in between hides who they are, without leaving a trace in a header.
type hiddenVisitors struct {
	// gateway is the machine a container runs on. Visitors only have its address
	// when the container network hides theirs.
	gateway netip.Addr

	mu       sync.Mutex
	started  time.Time
	total    int
	hits     map[netip.Addr]int
	programs map[string]struct{}
	last     netip.Addr
}

func (h *hiddenVisitors) observe(client netip.Addr, program string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total >= hiddenMinRequests && now.Sub(h.started) >= forwarderWindow {
		h.last = h.suspect()
		h.total = 0
	}
	if h.total == 0 {
		h.started, h.hits, h.programs = now, map[netip.Addr]int{}, map[string]struct{}{}
	}
	h.total++
	client = client.Unmap()
	if _, known := h.hits[client]; known || len(h.hits) < hiddenMaxAddresses {
		h.hits[client]++
	}
	if len(h.programs) < hiddenMinPrograms {
		h.programs[program] = struct{}{}
	}
}

func (h *hiddenVisitors) suspect() netip.Addr {
	for address, count := range h.hits {
		if geoip.IsLocal(address) && float64(count) >= hiddenMinShare*float64(h.total) &&
			(address == h.gateway || len(h.programs) >= hiddenMinPrograms) {
			return address
		}
	}
	return netip.Addr{}
}

func (h *hiddenVisitors) current() netip.Addr {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total < hiddenMinRequests {
		return h.last
	}
	return h.suspect()
}

func (m *Manager) observeVisitor(r *http.Request) {
	if _, inTunnel := deviceOf(r); inTunnel || forwardingHeader(r) != "" && !m.requestFromTrustedProxy(r) {
		return
	}
	if client, err := m.realClientIP(r); err == nil {
		m.hidden.observe(client, r.UserAgent(), time.Now())
	}
}

// HiddenVisitors returns the address everybody seems to have. It is not valid
// while visitors can be told apart. In a container its network is the reason.
func (m *Manager) HiddenVisitors() (address netip.Addr, container bool) {
	address = m.hidden.current()
	return address, address.IsValid() && address == m.hidden.gateway
}
