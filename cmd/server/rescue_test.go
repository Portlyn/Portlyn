package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func TestRescueCommand(t *testing.T) {
	cfg := config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "portlyn.db"), FrontendBaseURL: "http://localhost", FrontendBaseURLDefault: true, AuditHMACSecret: "0123456789abcdef0123456789abcdef", ProxyHTTPAddr: ":8000"}
	db, err := store.NewDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer closeDatabase(db)
	run := func(email string) (string, error) {
		var out bytes.Buffer
		err := rescue(t.Context(), &out, cfg, db, email)
		return out.String(), err
	}
	if _, err := run(""); err == nil {
		t.Fatal("works on an empty folder")
	}
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := run(""); err == nil || !strings.Contains(err.Error(), "no account yet") {
		t.Fatalf("got %v", err)
	}

	settings := store.NewAppSettingsStore(db)
	if err := settings.SeedDefaults(t.Context(), config.Config{FrontendBaseURL: "https://portlyn.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := settings.SetDashboardTemporaryHost(t.Context(), "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	users := store.NewUserStore(db)
	add := func(email, role string) {
		if err := users.Create(t.Context(), &domain.User{Email: email, Role: role, Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	add("viewer@example.com", domain.RoleViewer)
	add("admin@example.com", domain.RoleAdmin)
	printed, err := run("")
	if err != nil || !strings.Contains(printed, "admin@example.com") || !strings.Contains(printed, "https://portlyn.example.com/rescue#") || !strings.Contains(printed, "http://203.0.113.9:8000/rescue#") {
		t.Fatalf("%s %v", printed, err)
	}
	if _, err := run("viewer@example.com"); err == nil {
		t.Fatal("works for somebody who is no admin")
	}
	add("second@example.com", domain.RoleAdmin)
	if _, err := run(""); err == nil || !strings.Contains(err.Error(), "--email") {
		t.Fatalf("got %v", err)
	}
	if printed, err := run("Second@example.com"); err != nil || !strings.Contains(printed, "second@example.com") {
		t.Fatalf("%s %v", printed, err)
	}

	secret := strings.TrimSpace(printed[strings.LastIndex(printed, "#")+1:])
	entries, _, err := store.NewAuditStore(db, []byte(cfg.AuditHMACSecret)).List(t.Context(), store.AuditListParams{Limit: 10})
	if err != nil || len(entries) != 2 || entries[0].Action != "rescue_link_created" || strings.Contains(entries[1].Details, secret) {
		t.Fatalf("%+v %v", entries, err)
	}
	var stored int64
	if err := db.Model(&domain.LoginToken{}).Where("token = ?", secret).Count(&stored).Error; err != nil || stored != 0 {
		t.Fatalf("the code is stored as it is: %v", err)
	}
}

func TestStoredAddress(t *testing.T) {
	db, err := store.NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "portlyn.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer closeDatabase(db)
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	settings := store.NewAppSettingsStore(db)
	if err := settings.SeedDefaults(t.Context(), config.Config{FrontendBaseURL: "https://stored.example.com"}); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		cfg  config.Config
		want string
	}{
		{config.Config{FrontendBaseURL: "http://localhost", FrontendBaseURLDefault: true}, "https://stored.example.com"},
		{config.Config{FrontendBaseURL: "https://fixed.example.com"}, "https://fixed.example.com"},
		{config.Config{FrontendBaseURL: "http://localhost", FrontendBaseURLDefault: true, AllowInsecureDevMode: true}, "http://localhost"},
	} {
		cfg := item.cfg
		useStoredAddress(t.Context(), &cfg, settings)
		if cfg.FrontendBaseURL != item.want {
			t.Errorf("%+v: got %s", item, cfg.FrontendBaseURL)
		}
	}
	drifts, err := settings.SyncFromEnv(t.Context(), config.Config{FrontendBaseURL: "http://localhost", FrontendBaseURLDefault: true, RequireMFAForAdmins: true})
	if err != nil {
		t.Fatal(err)
	}
	if after, err := settings.Get(t.Context()); err != nil || after.FrontendBaseURL != "https://stored.example.com" {
		t.Fatalf("the default replaced the address: %+v %v", drifts, err)
	}
}
