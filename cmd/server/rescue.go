package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"

	"gorm.io/gorm"

	"portlyn/internal/audit"
	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func runRescue(args []string) error {
	fs := flag.NewFlagSet("rescue", flag.ContinueOnError)
	email := fs.String("email", "", "the admin to let in, needed when there are several")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errors.New("usage: portlyn rescue [--email EMAIL]")
	}
	cfg, db, err := openForMaintenance(config.Load)
	if err != nil {
		return err
	}
	defer closeDatabase(db)
	return rescue(context.Background(), os.Stdout, cfg, db, *email)
}

func rescue(ctx context.Context, out io.Writer, cfg config.Config, db *gorm.DB, email string) error {
	if !db.Migrator().HasTable("users") {
		return errors.New("there is no hub here. Run this where the hub runs, in Docker with docker exec")
	}
	admin, err := adminToRescue(ctx, store.NewUserStore(db), email)
	if err != nil {
		return err
	}
	settings := store.NewAppSettingsStore(db)
	settings.SetDataEncryptionSecrets(cfg.DataEncryptionSecrets())
	useStoredAddress(ctx, &cfg, settings)
	addresses := []string{cfg.FrontendBaseURL}
	if stored, err := settings.Get(ctx); err == nil && stored.DashboardTemporaryHost != "" {
		addresses = append(addresses, "http://"+urlHost(stored.DashboardTemporaryHost))
	}

	token, err := auth.NewRescueToken(ctx, store.NewLoginTokenStore(db), admin)
	if err != nil {
		return err
	}
	log := audit.NewDirectLogger(store.NewAuditStore(db, []byte(cfg.AuditHMACSecret)))
	if err := log.Log(ctx, nil, "rescue_link_created", "user", &admin.ID, map[string]any{"email": admin.Email}); err != nil {
		return fmt.Errorf("write the audit log: %w", err)
	}
	fmt.Fprintf(out, "Open this link within %.0f minutes to set a new password for %s:\n\n", auth.RescueTTL.Minutes(), admin.Email)
	for _, address := range addresses {
		// Behind the # it stays out of the logs of every proxy on the way.
		fmt.Fprintf(out, "  %s/rescue#%s\n", address, token)
	}
	fmt.Fprintln(out)
	return nil
}

func adminToRescue(ctx context.Context, users *store.UserStore, email string) (*domain.User, error) {
	all, err := users.List(ctx)
	if err != nil {
		return nil, err
	}
	var admins []domain.User
	var names []string
	for _, user := range all {
		if user.Role == domain.RoleAdmin && (email == "" || strings.EqualFold(user.Email, strings.TrimSpace(email))) {
			admins = append(admins, user)
			names = append(names, "  "+user.Email)
		}
	}
	switch {
	case len(admins) == 1:
		return &admins[0], nil
	case len(admins) > 1:
		return nil, fmt.Errorf("there are several admins, choose one with --email:\n%s", strings.Join(names, "\n"))
	case email != "":
		return nil, fmt.Errorf("there is no admin %s", email)
	case len(all) == 0:
		return nil, errors.New("there is no account yet. The link to set up the hub is in its log")
	default:
		return nil, errors.New("there is no admin")
	}
}

func urlHost(host string) string {
	if addr, err := netip.ParseAddr(host); err == nil && addr.Is6() {
		return "[" + host + "]"
	}
	return host
}
