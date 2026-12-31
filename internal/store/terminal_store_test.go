package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestTerminalSessionsEndFromAnotherHub(t *testing.T) {
	terminals := NewTerminalStore(newSessionTestDB(t))
	ctx, now := context.Background(), time.Now().UTC()
	item := domain.TerminalSession{ServiceID: 4, UserID: 7, Kind: domain.ServiceKindSSH, StartedAt: now, SeenAt: now}
	if err := terminals.CreateSession(ctx, &item); err != nil {
		t.Fatal(err)
	}
	if alive, err := terminals.TouchSession(ctx, item.ID, now.Add(time.Minute)); err != nil || !alive {
		t.Fatalf("an open session stays: %v %v", alive, err)
	}
	if gone, _ := terminals.AbandonedSessions(ctx, now.Add(30*time.Second)); len(gone) != 0 {
		t.Fatalf("a refreshed session is not abandoned: %v", gone)
	}
	if err := terminals.RequestEnd(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	if alive, err := terminals.TouchSession(ctx, item.ID, now); err != nil || alive {
		t.Fatalf("the session has to end: %v %v", alive, err)
	}
	if first, _ := terminals.DeleteSession(ctx, item.ID); !first {
		t.Fatal("the first hub removes the session")
	}
	if again, _ := terminals.DeleteSession(ctx, item.ID); again {
		t.Fatal("the end is reported twice")
	}
	if err := terminals.RequestEnd(ctx, item.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

func TestConfirmedHostKeyIsNotReplaced(t *testing.T) {
	terminals := NewTerminalStore(newSessionTestDB(t))
	ctx := context.Background()
	save := func(target, key string) string {
		t.Helper()
		saved, err := terminals.SaveHostKey(ctx, domain.ServiceHostKey{ServiceID: 4, Target: target, PublicKey: key, ConfirmedAt: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		return saved.PublicKey
	}
	if got := save("a:22", "one"); got != "one" {
		t.Fatalf("got %q", got)
	}
	if got := save("a:22", "two"); got != "one" {
		t.Fatalf("a second key replaced the confirmed one: %q", got)
	}
	if got := save("b:22", "two"); got != "two" {
		t.Fatalf("another target has its own key: %q", got)
	}
}
