package main

import (
	"context"
	"fmt"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/lockdown"
	"portlyn/internal/store"
)

const commandLine = "command line"

func runLockdown(args []string) error {
	if len(args) != 1 || args[0] != "on" && args[0] != "off" && args[0] != "status" {
		return fmt.Errorf("usage: portlyn lockdown on|off|status")
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	db, err := store.NewDatabase(cfg)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		return fmt.Errorf("migrate database: %w", err)
	}
	state, err := turnLockdown(ctx, store.NewLockdownStore(db), store.NewAuditStore(db, []byte(cfg.AuditHMACSecret)), args[0])
	if err != nil {
		return err
	}
	if !state.Active {
		fmt.Println("lockdown is off")
		return nil
	}
	fmt.Printf("lockdown is on since %s, started by %s\n", state.ChangedAt.Local().Format("2006-01-02 15:04"), state.ChangedBy)
	return nil
}

// turnLockdown only writes to the database. Running hubs read it every few seconds.
func turnLockdown(ctx context.Context, states *store.LockdownStore, log *store.AuditStore, command string) (domain.Lockdown, error) {
	if command == "status" {
		return states.Get(ctx)
	}
	state, changed, err := states.Set(ctx, command == "on", commandLine)
	if err != nil || !changed {
		return state, err
	}
	return state, log.Create(ctx, &domain.AuditLog{
		Timestamp:    state.ChangedAt,
		Action:       lockdown.AuditAction(state.Active),
		ResourceType: "lockdown",
		Details:      `{"source":"` + commandLine + `"}`,
	})
}
