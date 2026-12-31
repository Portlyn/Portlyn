package store

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func newJoinRace(t *testing.T) (*PortForwardStore, *JoinStore, *domain.PortForward, *domain.JoinLink) {
	t.Helper()
	ctx := context.Background()
	ports := newPortForwardTestStore(t)
	joins := NewJoinStore(ports.db)
	port := newForward("game", "udp", 7777, 1)
	if err := ports.Create(ctx, port); err != nil {
		t.Fatal(err)
	}
	link := &domain.JoinLink{Name: "friends", TokenHash: "a"}
	if err := joins.Create(ctx, link, []uint{port.ID}); err != nil {
		t.Fatal(err)
	}
	return ports, joins, port, link
}

func TestRemovingAGuestWinsAgainstAVisitAtTheSameTime(t *testing.T) {
	ctx := context.Background()
	_, joins, _, link := newJoinRace(t)
	tom, err := joins.Join(ctx, link.ID, "tom", "Tom", netip.MustParseAddr("192.0.2.1"))
	if err != nil {
		t.Fatal(err)
	}
	// The owner removes the guest after the visit has read it.
	err = joins.db.Callback().Query().After("gorm:query").Register("test:remove", func(db *gorm.DB) {
		if db.Statement.Table == "join_guests" {
			db.Session(&gorm.Session{NewDB: true}).Exec("UPDATE join_guests SET removed = true WHERE id = ?", tom.ID)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = joins.Join(ctx, link.ID, "tom", "", netip.MustParseAddr("192.0.2.2"))
	if err := joins.db.Callback().Query().Remove("test:remove"); err != nil {
		t.Fatal(err)
	}
	if got := grants(t, joins); len(got) != 0 {
		t.Fatalf("the removed guest has %v", got)
	}
}

func TestEndedLinksStayEnded(t *testing.T) {
	ctx := context.Background()
	_, joins, port, link := newJoinRace(t)
	addr := netip.MustParseAddr("192.0.2.1")
	past := time.Now().Add(-time.Second)
	if err := joins.Update(ctx, &domain.JoinLink{ID: link.ID, Name: "friends", ExpiresAt: &past}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := joins.Join(ctx, link.ID, "tom", "Tom", addr); !errors.Is(err, ErrNotFound) {
		t.Fatalf("joined after the end: %v", err)
	}
	stale, err := joins.GetByID(ctx, link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := joins.Delete(ctx, link.ID); err != nil {
		t.Fatal(err)
	}
	stale.ExpiresAt = nil
	if err := joins.Update(ctx, stale, []uint{port.ID}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("changed a deleted link: %v", err)
	}
	if _, err := joins.Join(ctx, link.ID, "tom", "Tom", addr); !errors.Is(err, ErrNotFound) {
		t.Fatalf("joined by a deleted link: %v", err)
	}
	if all, err := joins.List(ctx); err != nil || len(all) != 0 {
		t.Fatalf("the link is back: %+v, %v", all, err)
	}
}

func TestChangingTheEndLeavesThePortsAlone(t *testing.T) {
	ctx := context.Background()
	ports, joins, port, link := newJoinRace(t)
	opened, _ := ports.GetByID(ctx, port.ID)
	opened.JoinRequired = false
	if err := ports.Update(ctx, opened); err != nil {
		t.Fatal(err)
	}
	link.Name = "team"
	if err := joins.Update(ctx, link, nil); err != nil {
		t.Fatal(err)
	}
	stored, err := joins.GetByID(ctx, link.ID)
	if err != nil || stored.Name != "team" || len(stored.Ports) != 1 {
		t.Fatalf("%+v, %v", stored, err)
	}
	if now, _ := ports.GetByID(ctx, port.ID); now.JoinRequired {
		t.Fatal("the port closed again")
	}
}
