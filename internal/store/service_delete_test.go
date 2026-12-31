package store

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"portlyn/internal/domain"
)

func TestDeletingAServiceLeavesNothingBehind(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	zone := &domain.Domain{Name: "example.com", Type: "root"}
	mustCreate(t, db, zone)
	service := &domain.Service{Name: "Wiki", DomainID: zone.ID, Path: "/", TargetURL: "http://127.0.0.1:1"}
	mustCreate(t, db, service)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	foreignKeys := func(state string) {
		if err := db.Exec("PRAGMA foreign_keys = " + state).Error; err != nil {
			t.Fatal(err)
		}
	}
	kept := []string{
		"terminal_sessions", // They end by themselves, with a line in the audit log.
		"login_tokens",      // They expire.
		"uptime_hours",      // The monitoring removes them after a while.
		// The model has more columns than the table.
		"service_group_memberships",
	}
	parsed, err := schemas(db)
	if err != nil {
		t.Fatal(err)
	}
	foreignKeys("OFF")
	var tables []string
	for i, item := range parsed {
		field := item.LookUpField("service_id")
		if field == nil || slices.Contains(kept, item.Table) {
			continue
		}
		row := reflect.New(reflect.TypeOf(models()[i]).Elem())
		if err := field.Set(ctx, row.Elem(), service.ID); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(row.Interface()).Error; err != nil {
			t.Fatalf("%s: %v", item.Table, err)
		}
		tables = append(tables, item.Table)
	}
	foreignKeys("ON")
	if len(tables) < 8 {
		t.Fatalf("only %v", tables)
	}
	if err := NewServiceStore(db).Delete(ctx, service.ID); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		var left int64
		if err := db.Table(table).Where("service_id = ?", service.ID).Count(&left).Error; err != nil || left != 0 {
			t.Errorf("%s keeps %d rows, %v", table, left, err)
		}
	}
}
