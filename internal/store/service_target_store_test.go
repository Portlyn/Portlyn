package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func targetFixture(t *testing.T, db *gorm.DB) (*ServiceStore, *domain.Service, *domain.Node) {
	t.Helper()
	ctx := context.Background()
	site := &domain.Domain{Name: "example.com", Type: "root"}
	mustCreate(t, db, site)
	node := &domain.Node{Name: "nas", WGTunnelIP: "10.42.0.3"}
	mustCreate(t, db, node)
	services := NewServiceStore(db)
	item := &domain.Service{Name: "photos", DomainID: site.ID, Path: "/", TargetURL: "http://10.0.0.1", TLSMode: "offload", Enabled: true}
	if err := services.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	return services, item, node
}

func testTargets(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	services, item, node := targetFixture(t, db)
	item.Targets = append(item.AllTargets(), domain.ServiceTarget{URL: "http://10.0.0.2", NodeID: &node.ID, MAC: "00:11:22:33:44:55"})
	if err := services.UpdateWithTargets(ctx, item); err != nil {
		t.Fatal(err)
	}
	load := func() *domain.Service {
		t.Helper()
		routes, err := NewRoutingStore(db).GetRoutesForHost(ctx, "example.com")
		if err != nil || len(routes) != 1 {
			t.Fatalf("%+v %v", routes, err)
		}
		found, err := services.GetByID(ctx, item.ID)
		if err != nil || len(found.Targets) != len(routes[0].Service.Targets) {
			t.Fatalf("%+v %v", found, err)
		}
		return &routes[0].Service
	}
	saved := load().AllTargets()
	if len(saved) != 2 || saved[0].Port() != domain.ServiceTunnelPort(item.ID) || saved[1].Node == nil || saved[1].Port() < 10000 || saved[1].Port() >= 20000 {
		t.Fatalf("%+v", saved)
	}

	item.Targets = []domain.ServiceTarget{saved[1], saved[0]}
	item.TargetURL, item.NodeID = saved[1].URL, saved[1].NodeID
	if err := services.UpdateWithTargets(ctx, item); err != nil {
		t.Fatal(err)
	}
	turned := load().AllTargets()
	if turned[0].ID != saved[1].ID || turned[0].Port() != saved[1].Port() || turned[1].Port() != saved[0].Port() {
		t.Fatalf("changing the order changed ports: %+v", turned)
	}
	if err := NewNodeStore(db).Delete(ctx, node.ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("deleted a node that is in use: %v", err)
	}

	now := time.Now().UTC()
	for i, want := range []bool{true, false} {
		if got, err := services.ClaimWake(ctx, turned[0].ID, now.Add(time.Duration(i)*time.Second), time.Minute); err != nil || got != want {
			t.Fatalf("claim %d: %v %v", i, got, err)
		}
	}
	if got, err := services.ClaimWake(ctx, turned[0].ID, now.Add(time.Minute), time.Minute); err != nil || !got {
		t.Fatalf("a minute later: %v %v", got, err)
	}

	if err := services.Delete(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	var left int64
	if err := db.Model(&domain.ServiceTarget{}).Count(&left).Error; err != nil || left != 0 {
		t.Fatalf("%d targets without a service, %v", left, err)
	}
}

func TestTargetsKeepTheirPorts(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	testTargets(t, db)
}

func TestPostgresTargetsKeepTheirPorts(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	testTargets(t, db)
}

func TestMigration0019KeepsServices(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	services, item, _ := targetFixture(t, db)
	if err := Rollback(ctx, db, "0019_service_targets"); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable(&domain.ServiceTarget{}) || db.Migrator().HasColumn(&domain.Service{}, "health_path") {
		t.Fatal("the rollback left something behind")
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	found, err := services.GetByID(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	targets := found.AllTargets()
	if len(targets) != 1 || targets[0].URL != "http://10.0.0.1" || targets[0].Port() != domain.ServiceTunnelPort(item.ID) || found.HealthPath != "" || found.SpreadTargets {
		t.Fatalf("%+v", found)
	}
}
