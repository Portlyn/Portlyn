package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"portlyn/internal/config"
	"portlyn/internal/domain"
)

// The command line opens the database of a running hub.
func TestLockdownWhileAnotherProcessWrites(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "portlyn.db")}
	hub, err := NewDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, hub); err != nil {
		t.Fatal(err)
	}
	commandLine, err := NewDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond): // without a pause the other side may never get the lock
				_ = NewAuditStore(hub, nil).Create(ctx, &domain.AuditLog{Timestamp: time.Now(), Action: "service_access"})
			}
		}
	}()
	defer func() { close(stop); <-stopped }()

	states := NewLockdownStore(commandLine)
	for i := range 200 {
		if state, changed, err := states.Set(ctx, i%2 == 0, "command line"); err != nil || !changed || state.Active != (i%2 == 0) {
			t.Fatalf("change %d: %+v, %v, %v", i, state, changed, err)
		}
		if err := NewAuditStore(commandLine, nil).Create(ctx, &domain.AuditLog{Timestamp: time.Now(), Action: "lockdown_started"}); err != nil {
			t.Fatalf("change %d: %v", i, err)
		}
	}
}
