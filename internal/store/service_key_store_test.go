package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestKeysGoWithTheirService(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	service, _ := fillDatabase(t, db)
	keys := NewServiceKeyStore(db)
	for _, item := range []domain.ServiceKey{{ServiceID: service, Name: "Phone", Prefix: "plyk_1", KeyHash: "a"}, {ServiceID: service + 1, Name: "Other", Prefix: "plyk_2", KeyHash: "b"}} {
		if err := keys.Create(ctx, &item); err != nil {
			t.Fatal(err)
		}
	}
	if err := NewServiceStore(db).Delete(ctx, service); err != nil {
		t.Fatal(err)
	}
	if _, err := keys.FindByPrefix(ctx, "plyk_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a later service with the same number would inherit the key: %v", err)
	}
	if _, err := keys.FindByPrefix(ctx, "plyk_2"); err != nil {
		t.Fatal(err)
	}
}

func TestServiceKeysMigrationGoesBothWays(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, serviceKeysMigration.ID); err != nil || db.Migrator().HasTable(&domain.ServiceKey{}) {
		t.Fatalf("rollback: %v", err)
	}
	if err := Migrate(ctx, db); err != nil || !db.Migrator().HasTable(&domain.ServiceKey{}) {
		t.Fatalf("migrate again: %v", err)
	}
}

func TestPostgresServiceKeys(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	keys := NewServiceKeyStore(db)
	item := &domain.ServiceKey{ServiceID: 1, Name: "Phone", Prefix: "plyk_1", KeyHash: "a", Paths: domain.JSONStringSlice{"/api"}}
	if err := keys.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	if err := keys.TouchLastUsed(ctx, item.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	found, err := keys.FindByPrefix(ctx, "plyk_1")
	if err != nil || found.LastUsedAt == nil || len(found.Paths) != 1 || len(found.Methods) != 0 {
		t.Fatalf("%+v %v", found, err)
	}
	if _, err := keys.Delete(ctx, 2, item.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted through another service: %v", err)
	}
	if _, err := keys.Delete(ctx, 1, item.ID); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, serviceKeysMigration.ID); err != nil {
		t.Fatal(err)
	}
}
