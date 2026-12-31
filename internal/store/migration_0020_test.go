package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestServiceDeliveryIsAddedToExistingServices(t *testing.T) {
	checkDeliveryMigration(t, newMigrationTestDB(t))
}

func TestPostgresServiceDelivery(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	checkDeliveryMigration(t, db)
	dropEverything(t, db)
	checkWWWRedirect(t, db)
}

func TestWWWRedirect(t *testing.T) {
	checkWWWRedirect(t, newMigrationTestDB(t))
}

func checkDeliveryMigration(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, serviceDeliveryMigration.ID); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO domains (name, type) VALUES ('example.com', 'root')`,
		`INSERT INTO services (name, domain_id, target_url, tls_mode) VALUES ('app', 1, 'http://10.0.0.5', 'offload')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	item, err := NewServiceStore(db).GetByID(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if item.Domain.WWWRedirect != "" || item.Delivery.Maintenance.On || item.Delivery.Redirect != nil {
		t.Fatalf("unexpected defaults %+v", item)
	}
	item.Delivery = domain.ServiceDelivery{AnswerSeconds: 30, RequestHeaders: []domain.HeaderRule{{Name: "X-Token", Value: "abc"}}}
	if err := NewServiceStore(db).Update(ctx, item); err != nil {
		t.Fatal(err)
	}
	route, err := NewRoutingStore(db).GetRouteByID(ctx, "1")
	if err != nil || route.Delivery.AnswerSeconds != 30 || route.Delivery.RequestHeaders[0].Value != "abc" {
		t.Fatalf("%+v %v", route, err)
	}
}

func checkWWWRedirect(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	site := domain.Domain{Name: "Example.com", Type: "root", WWWRedirect: domain.WWWToBare, IPBlocklist: domain.JSONStringSlice{"198.51.100.0/24"}}
	other := domain.Domain{Name: "example.net", Type: "root", WWWRedirect: domain.WWWToWWW}
	mustCreate(t, db, &site)
	mustCreate(t, db, &other)
	mustCreate(t, db, &domain.Service{Name: "any", DomainID: site.ID, Subdomain: "*", Path: "/", TargetURL: "http://10.0.0.5", TLSMode: "offload", Enabled: true})
	routes := NewRoutingStore(db)
	target := func(host string) string {
		found, err := routes.GetRoutesForHost(ctx, host)
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != 1 {
			return ""
		}
		if found[0].Delivery.Redirect != nil && host == "www.example.com" && len(found[0].BlockCIDRs) != 1 {
			t.Error("the blocked networks of the domain are gone")
		}
		return found[0].TargetURL
	}
	for host, want := range map[string]string{
		"www.example.com": "//example.com", "example.com": "", "app.example.com": "http://10.0.0.5",
		"example.net": "//www.example.net", "www.example.net": "", "www.app.example.com": "",
	} {
		if got := target(host); got != want {
			t.Errorf("%s leads to %q, want %q", host, got, want)
		}
	}
	mustCreate(t, db, &domain.Service{Name: "own", DomainID: site.ID, Subdomain: "www", Path: "/", TargetURL: "http://10.0.0.6", TLSMode: "offload", Enabled: true})
	if got := target("www.example.com"); got != "http://10.0.0.6" {
		t.Errorf("a service at the www name is replaced by the redirect: %q", got)
	}
}
