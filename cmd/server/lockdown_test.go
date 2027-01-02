package main

import (
	"context"
	"path/filepath"
	"testing"

	"portlyn/internal/config"
	"portlyn/internal/store"
)

func TestLockdownFromTheCommandLine(t *testing.T) {
	ctx := context.Background()
	db, err := store.NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "portlyn.db")})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	states, log := store.NewLockdownStore(db), store.NewAuditStore(db, []byte("secret"))
	for _, command := range []string{"on", "on", "status"} {
		if state, err := turnLockdown(ctx, states, log, command); err != nil || !state.Active || state.ChangedBy != commandLine {
			t.Fatalf("%s: %+v, %v", command, state, err)
		}
	}
	if state, err := turnLockdown(ctx, states, log, "off"); err != nil || state.Active {
		t.Fatalf("%+v, %v", state, err)
	}
	entries, count, err := log.List(ctx, store.AuditListParams{ResourceType: "lockdown"})
	if err != nil || count != 2 || entries[0].Action != "lockdown_ended" || entries[1].Action != "lockdown_started" {
		t.Fatalf("%+v, %v", entries, err)
	}
	if _, err := log.VerifyChain(ctx); err != nil {
		t.Fatal(err)
	}
}
