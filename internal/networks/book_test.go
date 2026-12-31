package networks

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"testing"
	"time"

	"portlyn/internal/domain"
)

type fakeSource struct {
	items   []domain.NamedNetwork
	seen    []domain.NodeAddress
	devices []string
	err     error
}

func (f *fakeSource) List(context.Context) ([]domain.NamedNetwork, error) { return f.items, f.err }

func (f *fakeSource) NodeAddresses(context.Context) ([]domain.NodeAddress, error) { return f.seen, nil }

func (f *fakeSource) DeviceAddresses(context.Context) ([]string, error) { return f.devices, nil }

func (f *fakeSource) SaveNodeAddress(_ context.Context, item domain.NodeAddress) error {
	f.seen = append(f.seen, item)
	return nil
}

func TestBookResolvesEveryKind(t *testing.T) {
	ctx, node, now := context.Background(), uint(4), time.Now()
	source := &fakeSource{
		items: []domain.NamedNetwork{
			{ID: 1, Kind: domain.NetworkKindAddresses, Addresses: domain.JSONStringSlice{"203.0.113.0/24"}},
			{ID: 2, Kind: domain.NetworkKindNode, NodeID: &node},
			{ID: 3, Kind: domain.NetworkKindDevices},
		},
		seen: []domain.NodeAddress{
			{NodeID: 4, Source: "heartbeat", Family: 4, Address: "198.51.100.7", SeenAt: now},
			{NodeID: 4, Source: "tunnel", Family: 6, Address: "2001:db8:1:2:3::4", SeenAt: now},
			{NodeID: 5, Source: "tunnel", Family: 4, Address: "198.51.100.8", SeenAt: now},
		},
		devices: []string{"10.42.0.9"},
	}
	book := NewBook(source, slog.New(slog.DiscardHandler))
	at := func(id uint, address string) bool { return book.Contains(id, netip.MustParseAddr(address)) }
	if at(1, "203.0.113.9") {
		t.Fatal("an unread book contains somebody")
	}
	if err := book.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id      uint
		address string
		want    bool
	}{
		{1, "203.0.113.9", true}, {1, "198.51.100.7", false},
		{2, "198.51.100.7", true}, {2, "198.51.100.8", false}, {2, "2001:db8:1:2::1", true}, {2, "2001:db8:1:3::1", false},
		{3, "10.42.0.9", true}, {3, "10.42.0.1", false},
		{0, "203.0.113.9", false}, {9, "203.0.113.9", false},
	} {
		if got := at(tc.id, tc.address); got != tc.want {
			t.Errorf("network %d, %s: got %v", tc.id, tc.address, got)
		}
	}

	source.err = errors.New("database is gone")
	if book.Refresh(ctx) == nil || !at(1, "203.0.113.9") {
		t.Error("a failed read emptied the book")
	}
	source.err = nil
	book.now = func() time.Time { return now.Add(addressLifetime + time.Second) }
	if err := book.Refresh(ctx); err != nil || at(2, "198.51.100.7") {
		t.Errorf("the address of a silent node still counts, %v", err)
	}
}

type fakePeers map[string]netip.Addr

func (f fakePeers) PeerEndpoints() map[string]netip.Addr { return f }

type fakeNodes []domain.Node

func (f fakeNodes) List(context.Context) ([]domain.Node, error) { return f, nil }

func TestTunnelTellsWhereNodesAre(t *testing.T) {
	source := &fakeSource{}
	peers := fakePeers{
		"home":  netip.MustParseAddr("::ffff:203.0.113.7"),
		"lan":   netip.MustParseAddr("192.168.1.5"),
		"phone": netip.MustParseAddr("198.51.100.9"),
	}
	nodes := fakeNodes{{ID: 1, WGPublicKey: "home"}, {ID: 2, WGPublicKey: "lan"}, {ID: 3}}
	if err := recordPeers(context.Background(), peers, nodes, source); err != nil {
		t.Fatal(err)
	}
	if len(source.seen) != 1 || source.seen[0].NodeID != 1 || source.seen[0].Address != "203.0.113.7" || source.seen[0].Family != 4 {
		t.Fatalf("got %+v", source.seen)
	}
}
