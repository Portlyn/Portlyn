package store

import (
	"context"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestEnrollingTakesThePlaceOfAPreparedNode(t *testing.T) {
	nodes, tokens, _ := newNodeTestStores(t)
	ctx := context.Background()
	prepared := &domain.Node{Name: "nas", Description: "Basement", Status: domain.NodeStatusUnknown, AdvertisedSubnets: "10.0.0.0/24"}
	if err := nodes.Create(ctx, prepared); err != nil {
		t.Fatal(err)
	}
	enroll := func(hash string) *domain.Node {
		now := time.Now().UTC()
		node := &domain.Node{Name: "nas", HeartbeatTokenHash: hash, LastSeenAt: &now, LastHeartbeatAt: &now, Status: domain.NodeStatusOnline}
		if ok, err := nodes.EnrollWithToken(ctx, node, newSingleUseToken(t, tokens, hash).ID, true, now, nil); err != nil || !ok {
			t.Fatalf("enroll: %v, %v", ok, err)
		}
		return node
	}
	first := enroll("one")
	stored, err := nodes.GetByID(ctx, first.ID)
	if err != nil || first.ID != prepared.ID || stored.Description != "Basement" || stored.AdvertisedSubnets != "10.0.0.0/24" || stored.HeartbeatTokenHash != "one" {
		t.Fatalf("got %+v, %v", stored, err)
	}
	if second := enroll("two"); second.ID == first.ID {
		t.Fatal("a node that has connected must never be replaced")
	}

	now := time.Now().UTC()
	revoked := &domain.Node{Name: "attic", TunnelRevokedAt: &now}
	if err := nodes.Create(ctx, revoked); err != nil {
		t.Fatal(err)
	}
	next := &domain.Node{Name: "attic", HeartbeatTokenHash: "three", LastSeenAt: &now}
	if ok, err := nodes.EnrollWithToken(ctx, next, newSingleUseToken(t, tokens, "three").ID, true, now, nil); err != nil || !ok || next.ID == revoked.ID {
		t.Fatalf("a revoked node was taken over: %v, %v", ok, err)
	}
}
