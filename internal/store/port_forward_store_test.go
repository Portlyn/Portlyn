package store

import (
	"context"
	"errors"
	"testing"

	"portlyn/internal/domain"
)

func newForward(name, protocol string, port, count int) *domain.PortForward {
	return &domain.PortForward{Name: name, Protocol: protocol, ListenPort: port, PortCount: count, TargetHost: "192.168.1.5", TargetPort: port}
}

func newPortForwardTestStore(t *testing.T) *PortForwardStore {
	t.Helper()
	db := newMigrationTestDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return NewPortForwardStore(db)
}

func TestPortForwardStoreRejectsOverlappingPorts(t *testing.T) {
	s := newPortForwardTestStore(t)
	ctx := context.Background()
	if err := s.Create(ctx, newForward("valheim", domain.PortProtocolUDP, 2456, 3)); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		item     *domain.PortForward
		conflict bool
	}{
		{newForward("same", domain.PortProtocolUDP, 2458, 1), true},
		{newForward("both", domain.PortProtocolTCPUDP, 2450, 7), true},
		{newForward("tcp", domain.PortProtocolTCP, 2456, 3), false},
		{newForward("next", domain.PortProtocolUDP, 2459, 1), false},
	}
	for _, tc := range cases {
		err := s.Create(ctx, tc.item)
		var conflict *PortConflictError
		if errors.As(err, &conflict) != tc.conflict || (err != nil && !tc.conflict) {
			t.Errorf("%s: got %v, want conflict %v", tc.item.Name, err, tc.conflict)
		}
	}
}

func TestPortForwardStoreMovesTunnelPortOnlyWithTarget(t *testing.T) {
	s := newPortForwardTestStore(t)
	ctx := context.Background()
	item := newForward("minecraft", domain.PortProtocolTCP, 25565, 1)
	item.Enabled = false
	if err := s.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	created, err := s.GetByID(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if created.Enabled {
		t.Fatal("disabled forward came back enabled")
	}
	first := created.TunnelPort
	if first < tunnelPortFirst || first > tunnelPortLast {
		t.Fatalf("tunnel port %d out of range", first)
	}

	created.Name, created.Enabled = "renamed", true
	if err := s.Update(ctx, created); err != nil {
		t.Fatal(err)
	}
	if created.TunnelPort != first {
		t.Fatal("rename moved the tunnel port")
	}
	created.TargetHost = "192.168.1.6"
	if err := s.Update(ctx, created); err != nil {
		t.Fatal(err)
	}
	stored, err := s.GetByID(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.TunnelPort == first || stored.TargetHost != "192.168.1.6" || stored.CreatedAt.IsZero() {
		t.Fatalf("unexpected forward after target change: %+v", stored)
	}

	if err := s.Delete(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(ctx, stored); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update after delete: %v", err)
	}
}

func TestFreeTunnelPortFindsTheOnlyGap(t *testing.T) {
	others := []domain.PortForward{
		{TunnelPort: tunnelPortFirst, PortCount: 2000},
		{TunnelPort: tunnelPortFirst + 2010, PortCount: tunnelPortLast - tunnelPortFirst - 2009},
	}
	if port, ok := freeTunnelPort(others, 0, 10); !ok || port != tunnelPortFirst+2000 {
		t.Fatalf("got %d, %v", port, ok)
	}
	if _, ok := freeTunnelPort(others, 0, 11); ok {
		t.Fatal("found room for 11 ports in a gap of 10")
	}
}
