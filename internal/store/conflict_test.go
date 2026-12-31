package store

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestTakenNamesAreConflicts(t *testing.T) {
	db := newMigrationTestDB(t)
	checkTakenNames(t, db)
}

func TestPostgresTakenNamesAreConflicts(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	checkTakenNames(t, db)
}

func checkTakenNames(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	domains, groups := NewDomainStore(db), NewGroupStore(db)
	serviceGroups, providers := NewServiceGroupStore(db), NewDNSProviderStore(db)
	for name, create := range map[string]func() error{
		"domain":        func() error { return domains.Create(ctx, &domain.Domain{Name: "example.com", Type: "root"}) },
		"group":         func() error { return groups.Create(ctx, &domain.Group{Name: "family"}) },
		"service group": func() error { return serviceGroups.Create(ctx, &domain.ServiceGroup{Name: "media"}) },
		"dns provider":  func() error { return providers.Create(ctx, &domain.DNSProvider{Name: "home", Type: "cloudflare"}) },
	} {
		if err := create(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if err := create(); !errors.Is(err, ErrConflict) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	second := &domain.Domain{Name: "example.org", Type: "root"}
	if err := domains.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	second.Name = "example.com"
	if err := domains.Update(ctx, second); !errors.Is(err, ErrConflict) {
		t.Errorf("renaming to a taken name: %v", err)
	}
}

func TestDeletedProviderLeavesItsDomains(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	provider := &domain.DNSProvider{Name: "home", Type: "cloudflare"}
	if err := NewDNSProviderStore(db).Create(ctx, provider); err != nil {
		t.Fatal(err)
	}
	site := &domain.Domain{Name: "example.com", Type: "root", DNSProviderID: &provider.ID}
	if err := NewDomainStore(db).Create(ctx, site); err != nil {
		t.Fatal(err)
	}
	if err := NewDNSProviderStore(db).Delete(ctx, provider.ID); err != nil {
		t.Fatal(err)
	}
	if stored, err := NewDomainStore(db).GetByID(ctx, site.ID); err != nil || stored.DNSProviderID != nil {
		t.Fatalf("got %+v %v", stored, err)
	}
}
