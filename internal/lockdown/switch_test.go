package lockdown

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"portlyn/internal/domain"
)

type fakeStore struct {
	state domain.Lockdown
	err   error
}

func (f *fakeStore) Get(context.Context) (domain.Lockdown, error) { return f.state, f.err }

func (f *fakeStore) Set(_ context.Context, active bool, by string) (domain.Lockdown, bool, error) {
	changed := f.state.Active != active
	f.state = domain.Lockdown{Active: active, ChangedBy: by}
	return f.state, changed, f.err
}

func TestSwitchFollowsTheDatabase(t *testing.T) {
	ctx, shared := context.Background(), &fakeStore{}
	first, err := New(ctx, shared, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	second, _ := New(ctx, shared, slog.New(slog.DiscardHandler))
	turns := 0
	second.OnChange(func(context.Context) { turns++ })
	open, done := second.WhileOpen(ctx)
	defer done()

	if _, changed, err := first.Set(ctx, true, "lena"); err != nil || !changed || !first.Closes(false) || first.Closes(true) {
		t.Fatalf("changed %v, %v", changed, err)
	}
	for range 2 {
		if err := second.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !second.Closes(false) || turns != 1 {
		t.Fatalf("the other hub: closes %v, %d turns", second.Closes(false), turns)
	}
	select {
	case <-open.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("what was open goes on")
	}
	ports := second.OpenPorts([]domain.PortForward{{ID: 1}, {ID: 2, StaysOpen: true}})
	if len(ports) != 1 || ports[0].ID != 2 {
		t.Fatalf("open ports: %+v", ports)
	}

	shared.err = errors.New("database is gone")
	if second.Refresh(ctx) == nil || !second.Closes(false) {
		t.Fatal("a failed read ended the lockdown")
	}
	if _, err := New(ctx, shared, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("a hub that cannot read the state starts as if it was open")
	}
	shared.err = nil
	if _, _, err := first.Set(ctx, false, "lena"); err != nil || second.Refresh(ctx) != nil || second.Closes(false) || turns != 2 {
		t.Fatalf("after the end: %v, %d turns", err, turns)
	}
	if again, stop := second.WhileOpen(ctx); again.Err() != nil {
		t.Fatal("new visitors are cut off after the end")
	} else {
		stop()
	}
	if (*Switch)(nil).Closes(false) {
		t.Fatal("a missing switch closes everything")
	}
}
