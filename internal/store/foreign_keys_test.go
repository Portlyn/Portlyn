package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/domain"
)

func TestForeignKeysSurviveANewConnection(t *testing.T) {
	db, err := NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "portlyn.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	sqlDB.SetConnMaxLifetime(time.Nanosecond)
	time.Sleep(time.Millisecond)

	var enabled, timeout int
	if err := db.Raw("PRAGMA foreign_keys").Scan(&enabled).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw("PRAGMA busy_timeout").Scan(&timeout).Error; err != nil {
		t.Fatal(err)
	}
	if enabled != 1 || timeout != 5000 {
		t.Fatalf("a renewed connection has foreign_keys=%d busy_timeout=%d", enabled, timeout)
	}
}

func TestMigrateRepairsRowsLeftBehindWithoutForeignKeys(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	site := domain.Domain{Name: "example.com", Type: "root"}
	mustCreate(t, db, &site)
	user := domain.User{Email: "lena@example.com", PasswordHash: "x", Role: domain.RoleViewer, Active: true}
	mustCreate(t, db, &user)
	node := domain.Node{Name: "nas"}
	mustCreate(t, db, &node)
	group := domain.ServiceGroup{Name: "media"}
	mustCreate(t, db, &group)
	service := domain.Service{Name: "app", DomainID: site.ID, Path: "/", TargetURL: "http://127.0.0.1:80", TLSMode: "offload", AuthPolicy: "authenticated", Enabled: true, NodeID: &node.ID, ServiceGroups: []domain.ServiceGroup{group}}
	mustCreate(t, db, &service)
	mustCreate(t, db, &domain.Session{UserID: user.ID, ExpiresAt: time.Now().Add(time.Hour)})

	for _, statement := range []string{
		"PRAGMA foreign_keys = OFF",
		"DELETE FROM users",
		"DELETE FROM nodes",
		"DELETE FROM service_groups",
		"PRAGMA foreign_keys = ON",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("a restart must repair the database: %v", err)
	}
	var violations int64
	if err := db.Raw("SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&violations).Error; err != nil || violations != 0 {
		t.Fatalf("%d violations left, %v", violations, err)
	}
	var stored domain.Service
	if err := db.First(&stored, service.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.NodeID != nil || stored.Enabled {
		t.Fatalf("a service of a missing node must be paused, not sent to the hub: node %v, enabled %t", stored.NodeID, stored.Enabled)
	}
}

func TestMigrateStartsWithViolationsItCannotRepair(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	site := domain.Domain{Name: "example.com", Type: "root"}
	mustCreate(t, db, &site)
	mustCreate(t, db, &domain.Service{Name: "app", DomainID: site.ID, Path: "/", TargetURL: "http://127.0.0.1:80", TLSMode: "offload", AuthPolicy: "authenticated"})
	for _, statement := range []string{"PRAGMA foreign_keys = OFF", "DELETE FROM domains", "PRAGMA foreign_keys = ON"} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
}

func TestDeletesTakeDependentRowsAlong(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	site := domain.Domain{Name: "example.com", Type: "root"}
	mustCreate(t, db, &site)
	group := domain.ServiceGroup{Name: "media"}
	mustCreate(t, db, &group)
	service := domain.Service{Name: "app", DomainID: site.ID, Path: "/", TargetURL: "http://127.0.0.1:80", TLSMode: "offload", AuthPolicy: "authenticated", ServiceGroups: []domain.ServiceGroup{group}}
	mustCreate(t, db, &service)
	other := domain.Service{Name: "other", DomainID: site.ID, Subdomain: "other", Path: "/", TargetURL: "http://127.0.0.1:81", TLSMode: "offload", AuthPolicy: "authenticated", ServiceGroups: []domain.ServiceGroup{group}}
	mustCreate(t, db, &other)
	user := domain.User{Email: "lena@example.com", PasswordHash: "x", Role: domain.RoleViewer, Active: true}
	mustCreate(t, db, &user)
	mustCreate(t, db, &domain.Session{UserID: user.ID, ExpiresAt: time.Now().Add(time.Hour)})
	mustCreate(t, db, &domain.LoginToken{UserID: &user.ID, ExpiresAt: time.Now().Add(time.Hour)})

	if err := NewUserStore(db).Delete(ctx, user.ID); err != nil {
		t.Fatalf("delete a user who has signed in: %v", err)
	}
	if err := NewServiceStore(db).Delete(ctx, service.ID); err != nil {
		t.Fatalf("delete a service of a group: %v", err)
	}
	if err := NewServiceGroupStore(db).Delete(ctx, group.ID); err != nil {
		t.Fatalf("delete a group with services: %v", err)
	}
	for _, table := range []string{"sessions", "login_tokens", "service_group_memberships"} {
		var rows int64
		if err := db.Table(table).Count(&rows).Error; err != nil || rows != 0 {
			t.Fatalf("%s keeps %d rows, %v", table, rows, err)
		}
	}
	if err := NewDomainStore(db).Delete(ctx, site.ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("deleting a used domain returned %v", err)
	}
}

func mustCreate(t *testing.T, db *gorm.DB, item any) {
	t.Helper()
	if err := db.Create(item).Error; err != nil {
		t.Fatal(err)
	}
}
