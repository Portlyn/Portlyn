package store

import (
	"context"
	"errors"
	"testing"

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
