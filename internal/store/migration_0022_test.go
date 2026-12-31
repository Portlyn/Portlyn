package store

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestAccessRulesMigrationKeepsWhatIsThere(t *testing.T) {
	checkAccessRulesMigration(t, newMigrationTestDB(t))
}

func TestPostgresAccessRulesMigration(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	checkAccessRulesMigration(t, db)
}

func checkAccessRulesMigration(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, "0022_access_rules_and_lockdown"); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable("named_networks") || db.Migrator().HasTable("lockdowns") || db.Migrator().HasColumn(&domain.Service{}, "stays_open") {
		t.Fatal("rollback left something behind")
	}
	for _, statement := range []string{
		`INSERT INTO domains (name, type) VALUES ('example.com', 'root')`,
		`INSERT INTO services (name, domain_id, path, target_url, tls_mode, access_rules) VALUES ('photos', 1, '/', 'http://10.0.0.5', 'offload', '[{"name":"lan","action":"allow","sources":["10.0.0.0/8"],"paths":["/api"]}]')`,
		`INSERT INTO service_groups (name, default_access_policy) VALUES ('family', '{"access_mode":"public"}')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	service, err := NewServiceStore(db).GetByID(ctx, 1)
	if err != nil || service.StaysOpen || len(service.AccessRules) != 1 || service.AccessRules[0].Paths[0] != "/api" || len(service.AccessRules[0].Methods) != 0 {
		t.Fatalf("%+v, %v", service, err)
	}
	group, err := NewServiceGroupStore(db).GetByID(ctx, 1)
	if err != nil || len(group.AccessRules) != 0 {
		t.Fatalf("%+v, %v", group, err)
	}

	states := NewLockdownStore(db)
	if state, err := states.Get(ctx); err != nil || state.Active {
		t.Fatalf("%+v, %v", state, err)
	}
	for _, active := range []bool{true, false, true} {
		if state, changed, err := states.Set(ctx, active, "lena"); err != nil || !changed || state.Active != active {
			t.Fatalf("%+v, %v", state, err)
		}
	}
	if state, changed, err := states.Set(ctx, true, "max"); err != nil || changed || state.ChangedBy != "lena" {
		t.Fatalf("a second switch took over: %+v, %v", state, err)
	}

	networks := NewNamedNetworkStore(db)
	now := time.Now().UTC().Truncate(time.Second)
	for _, item := range []domain.NodeAddress{
		{NodeID: 1, Source: "tunnel", Family: 4, Address: "203.0.113.7", SeenAt: now},
		{NodeID: 1, Source: "tunnel", Family: 4, Address: "203.0.113.7", SeenAt: now.Add(time.Second)},
		{NodeID: 1, Source: "tunnel", Family: 6, Address: "2001:db8::1", SeenAt: now},
		{NodeID: 1, Source: "tunnel", Family: 6, Address: "2001:db8::2", SeenAt: now.Add(time.Second)},
	} {
		if err := networks.SaveNodeAddress(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	seen, err := networks.NodeAddresses(ctx)
	if err != nil || len(seen) != 2 || !seen[0].SeenAt.Equal(now) || seen[1].Address != "2001:db8::2" {
		t.Fatalf("%+v, %v", seen, err)
	}
	if err := networks.Create(ctx, &domain.NamedNetwork{Name: "Home", Kind: domain.NetworkKindDevices}); err != nil {
		t.Fatal(err)
	}
	if used, err := networks.UsedBy(ctx, 1); err != nil || len(used) != 0 {
		t.Fatalf("%v, %v", used, err)
	}
}
