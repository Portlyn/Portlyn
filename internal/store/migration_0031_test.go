package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestStartPageMigrationShowsNoOldPort(t *testing.T) {
	startPageAfterUpgrade(t, newMigrationTestDB(t))
}

func TestPostgresStartPageMigrationShowsNoOldPort(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	startPageAfterUpgrade(t, db)
}

func startPageAfterUpgrade(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, "0031_start_page_ports"); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO port_forwards (name, protocol, listen_port, port_count, target_host, target_port, tunnel_port, proxy_protocol, ip_allowlist, ip_blocklist, allowed_countries, blocked_countries, enabled)
		VALUES ('Old', 'tcp', 7777, 1, '127.0.0.1', 7777, 60000, false, '[]', '[]', '[]', '[]', true)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	items, err := NewPortForwardStore(db).List(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("%v %v", items, err)
	}
	if items[0].ShownTo(&domain.User{ID: 1, Active: true}, nil) || items[0].StartPageUsers == nil {
		t.Errorf("%+v", items[0].StartPage)
	}
	joins := NewJoinStore(db)
	first, err := joins.StartPageLink(ctx, items[0], []uint{items[0].ID}, "a")
	if err != nil {
		t.Fatal(err)
	}
	second, err := joins.StartPageLink(ctx, items[0], []uint{items[0].ID}, "b")
	if err != nil || second.ID != first.ID || len(second.Ports) != 1 {
		t.Errorf("%+v %v", second, err)
	}
}
