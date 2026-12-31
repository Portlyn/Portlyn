// Package networks keeps the addresses behind named networks at hand, so that
// limits and access rules can ask for them on every request.
package networks

import (
	"context"
	"log/slog"
	"net/netip"
	"slices"
	"sync/atomic"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

const (
	refreshInterval = 3 * time.Second
	// addressLifetime is how long the last address of a silent node counts.
	// Providers hand a freed address to somebody else.
	addressLifetime = 15 * time.Minute
)

type Source interface {
	List(ctx context.Context) ([]domain.NamedNetwork, error)
	NodeAddresses(ctx context.Context) ([]domain.NodeAddress, error)
	DeviceAddresses(ctx context.Context) ([]string, error)
}

// Book is read again every few seconds. That is how a hub learns what happened
// on another one, and how a network follows its node.
type Book struct {
	source  Source
	logger  *slog.Logger
	now     func() time.Time
	entries atomic.Pointer[map[uint][]netip.Prefix]
}

func NewBook(source Source, logger *slog.Logger) *Book {
	return &Book{source: source, logger: logger, now: time.Now}
}

func (b *Book) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(refreshInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := b.Refresh(ctx); err != nil && ctx.Err() == nil {
					b.logger.Warn("named networks: reading failed", "error", err)
				}
			}
		}
	}()
}

func (b *Book) Contains(id uint, addr netip.Addr) bool {
	return limits.Contains(b.Prefixes(id), addr)
}

func (b *Book) Prefixes(id uint) []netip.Prefix {
	if entries := b.entries.Load(); entries != nil {
		return (*entries)[id]
	}
	return nil
}

func (b *Book) Refresh(ctx context.Context) error {
	items, err := b.source.List(ctx)
	if err != nil {
		return err
	}
	has := func(kind string) bool {
		return slices.ContainsFunc(items, func(item domain.NamedNetwork) bool { return item.Kind == kind })
	}
	var nodes map[uint][]netip.Prefix
	if has(domain.NetworkKindNode) {
		seen, err := b.source.NodeAddresses(ctx)
		if err != nil {
			return err
		}
		nodes = b.nodePrefixes(seen)
	}
	var devices []netip.Prefix
	if has(domain.NetworkKindDevices) {
		addresses, err := b.source.DeviceAddresses(ctx)
		if err != nil {
			return err
		}
		devices = limits.ParseLists(addresses, nil).Allow
	}
	entries := make(map[uint][]netip.Prefix, len(items))
	for _, item := range items {
		switch item.Kind {
		case domain.NetworkKindAddresses:
			entries[item.ID] = limits.ParseLists(item.Addresses, nil).Allow
		case domain.NetworkKindNode:
			if item.NodeID != nil {
				entries[item.ID] = nodes[*item.NodeID]
			}
		case domain.NetworkKindDevices:
			entries[item.ID] = devices
		}
	}
	b.entries.Store(&entries)
	return nil
}

// Recent tells whether a node still has the address.
func (b *Book) Recent(item domain.NodeAddress) bool {
	return !item.SeenAt.Before(b.now().Add(-addressLifetime))
}

func (b *Book) nodePrefixes(seen []domain.NodeAddress) map[uint][]netip.Prefix {
	out := make(map[uint][]netip.Prefix)
	for _, item := range seen {
		addr, err := netip.ParseAddr(item.Address)
		if err != nil || !b.Recent(item) {
			continue
		}
		if prefix := around(addr); !slices.Contains(out[item.NodeID], prefix) {
			out[item.NodeID] = append(out[item.NodeID], prefix)
		}
	}
	return out
}

// around is what one household shares: a single IPv4 address, a /64 with IPv6.
func around(addr netip.Addr) netip.Prefix {
	bits := addr.BitLen()
	if addr.Is6() {
		bits = 64
	}
	return netip.PrefixFrom(addr, bits).Masked()
}
