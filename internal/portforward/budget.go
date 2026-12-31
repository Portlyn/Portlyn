package portforward

import (
	"net/netip"
	"sync"

	"portlyn/internal/domain"
)

// budget limits connections that nobody vouches for yet, in total and for each
// network.
type budget struct {
	total, perSource int

	mu     sync.Mutex
	open   int
	source map[netip.Prefix]int
}

func (b *budget) take(addr netip.Addr) bool {
	key := domain.GuestNetwork(addr)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open >= b.total || b.source[key] >= b.perSource {
		return false
	}
	if b.source == nil {
		b.source = make(map[netip.Prefix]int)
	}
	b.open++
	b.source[key]++
	return true
}

func (b *budget) give(addr netip.Addr) {
	key := domain.GuestNetwork(addr)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.open--
	if b.source[key]--; b.source[key] <= 0 {
		delete(b.source, key)
	}
}
