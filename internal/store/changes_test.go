package store

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func testChanges(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	services, item, node := targetFixture(t, db)
	users := NewUserStore(db)
	lena := &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
	mustCreate(t, db, lena)
	key := &domain.ServiceKey{ServiceID: item.ID, Name: "Phone", Prefix: "abc", KeyHash: "x"}
	mustCreate(t, db, key)
	now := time.Now().UTC()
	link := &domain.SharedLink{ServiceID: item.ID, Name: "Tom", TokenHash: "x"}
	mustCreate(t, db, link)
	visit := &domain.Visit{ID: "v", ServiceID: item.ID, Method: "pin", FirstSeenAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}
	mustCreate(t, db, visit)
	joins, port := NewJoinStore(db), &domain.PortForward{Name: "Survival", Protocol: "tcp", ListenPort: 25565, TargetHost: "192.0.2.1", TargetPort: 25565}
	mustCreate(t, db, port)
	party := &domain.JoinLink{Name: "Friends", TokenHash: "y"}
	if err := joins.Create(ctx, party, []uint{port.ID}); err != nil {
		t.Fatal(err)
	}
	guest, err := joins.Join(ctx, party.ID, "browser", "Tom", netip.MustParseAddr("203.0.113.5"))
	if err != nil {
		t.Fatal(err)
	}
	changes, visits := NewChangeStore(db), NewVisitStore(db)

	for _, step := range []struct {
		name  string
		noted bool
		do    func() error
	}{
		{"nothing", false, func() error { return nil }},
		{"service", true, func() error { return services.Update(ctx, item) }},
		{"person closed", true, func() error { return users.UpdateColumns(ctx, lena.ID, map[string]any{"active": false}) }},
		{"password", true, func() error { return users.UpdateFields(ctx, lena, "PasswordHash") }},
		{"sign-in", false, func() error { return users.UpdateLastLogin(ctx, lena.ID, now) }},
		{"language", false, func() error { return users.UpdateColumns(ctx, lena.ID, map[string]any{"language": "de"}) }},
		{"key used", false, func() error { return NewServiceKeyStore(db).TouchLastUsed(ctx, key.ID, now) }},
		{"heartbeat", false, func() error { return NewNodeStore(db).UpdateHeartbeat(ctx, node) }},
		{"node", true, func() error { return NewNodeStore(db).Update(ctx, node) }},
		{"visit goes on", false, func() error { return visits.Seen(ctx, visit.ID, "203.0.113.5", "", now.Add(time.Hour)) }},
		{"visit over", true, func() error { return visits.End(ctx, visit.ID, now) }},
		{"link over", true, func() error {
			_, err := visits.EndLink(ctx, item.ID, link.ID, now)
			mustCreate(t, db, &domain.Group{Name: "Family"})
			return err
		}},
		{"undone", false, func() error {
			failed := errors.New("no")
			if err := db.Transaction(func(tx *gorm.DB) error { return errors.Join(NewServiceStore(tx).Update(ctx, item), failed) }); !errors.Is(err, failed) {
				return err
			}
			return nil
		}},
		{"guest moves", false, func() error {
			_, err := joins.Join(ctx, party.ID, "browser", "Tom", netip.MustParseAddr("203.0.113.6"))
			return err
		}},
		{"guest removed", true, func() error { return joins.SetGuestRemoved(ctx, party.ID, guest.ID, true) }},
		{"join link gone", true, func() error { return joins.Delete(ctx, party.ID) }},
		{"key gone", true, func() error { return db.Delete(key).Error }},
	} {
		before, err := changes.Stamp(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if after, err := changes.Stamp(ctx); err != nil || (after != before) != step.noted {
			t.Errorf("%s: %+v became %+v %v", step.name, before, after, err)
		}
	}

	for range 2*keptChanges + 1 {
		mustCreate(t, db, &change{})
	}
	if _, err := changes.Stamp(ctx); err != nil {
		t.Fatal(err)
	}
	if stamp, _ := changes.Stamp(ctx); stamp.Count != keptChanges {
		t.Errorf("%d are kept", stamp.Count)
	}
}

func TestChanges(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	testChanges(t, db)
}

func TestPostgresChanges(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	testChanges(t, db)
}

func TestTheTablesOfChangesExist(t *testing.T) {
	known, err := schemas(newMigrationTestDB(t))
	if err != nil {
		t.Fatal(err)
	}
	columns := map[string][]string{}
	for _, table := range known {
		columns[table.Table] = table.DBNames
	}
	for table, names := range decisive {
		for _, name := range names {
			if !slices.Contains(columns[table], name) {
				t.Errorf("%s has no %s", table, name)
			}
		}
		if columns[table] == nil {
			t.Errorf("there is no %s", table)
		}
	}
	for table, name := range ending {
		if !slices.Contains(columns[table], name) {
			t.Errorf("%s has no %s", table, name)
		}
	}
}
