package store

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestUploadedCountryDatabases(t *testing.T) {
	uploadCountryDatabases(t, newMigrationTestDB(t))
}

func TestPostgresUploadedCountryDatabases(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	uploadCountryDatabases(t, db)
}

func uploadCountryDatabases(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := NewForwarderReportStore(db).Save(ctx, domain.ForwarderReport{}); err != nil {
		t.Fatal(err)
	}
	uploads := NewCountryDatabaseStore(db)
	for _, item := range [][3]string{{"country", "aa", "old"}, {"asn", "bb", "operators"}, {"country", "cc", "new"}} {
		if err := uploads.Save(ctx, item[0], item[1], []byte(item[2])); err != nil {
			t.Fatal(err)
		}
	}
	hashes, err := uploads.Hashes(ctx)
	if err != nil || len(hashes) != 2 || hashes["country"] != "cc" || hashes["asn"] != "bb" {
		t.Fatalf("got %v, %v", hashes, err)
	}
	if content, err := uploads.Load(ctx, "country"); err != nil || string(content) != "new" {
		t.Fatalf("got %q, %v", content, err)
	}
	if err := db.Create(&domain.DistributedKV{Bucket: countryDatabaseBucket, Key: "country:0a", Value: []byte("same time")}).Error; err != nil {
		t.Fatal(err)
	}
	if hashes, err := uploads.Hashes(ctx); err != nil || hashes["country"] != "0a" {
		t.Fatalf("got %v, %v", hashes, err)
	}
	if content, err := uploads.Load(ctx, "country"); err != nil || string(content) != "same time" {
		t.Fatalf("got %q, %v", content, err)
	}
	if err := uploads.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := uploads.Load(ctx, "country"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if report, err := NewForwarderReportStore(db).Load(ctx); err != nil || report == nil {
		t.Fatalf("other entries are gone: %v, %v", report, err)
	}
}

// upgradeCountryDatabase goes back to the release before and upgrades again.
func upgradeCountryDatabase(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	const id = "0008_country_database"
	for _, tc := range []struct {
		name    string
		path    string
		blocked domain.JSONStringSlice
		enabled bool
	}{
		{"nothing set", "", nil, false},
		{"own file", "/data/GeoLite2-Country.mmdb", nil, true},
		{"rule without a file", "", domain.JSONStringSlice{"RU"}, true},
	} {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		for _, model := range []any{&domain.Service{}, &domain.Domain{}, &domain.PortForward{}, &domain.AppSettings{}} {
			if err := db.Where("1 = 1").Delete(model).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Create(&domain.AppSettings{ID: appSettingsSingletonID, GeoIPDBPath: tc.path}).Error; err != nil {
			t.Fatal(err)
		}
		item := &domain.Domain{Name: "example.test", Type: "root"}
		if err := NewDomainStore(db).Create(ctx, item); err != nil {
			t.Fatal(err)
		}
		if err := NewServiceStore(db).Create(ctx, &domain.Service{Name: "photos", DomainID: item.ID, Path: "/", TargetURL: "http://10.0.0.5", TLSMode: "offload", BlockedCountries: tc.blocked}); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&domain.PortForward{Name: "game", Protocol: "tcp", ListenPort: 1, PortCount: 1, TargetHost: "10.0.0.5", TargetPort: 1}).Error; err != nil {
			t.Fatal(err)
		}
		if err := Rollback(ctx, db, id); err != nil {
			t.Fatal(err)
		}
		if db.Migrator().HasColumn(&domain.Service{}, "blocked_asns") || db.Migrator().HasColumn(&domain.AppSettings{}, "country_database_enabled") {
			t.Fatal("rollback left columns behind")
		}

		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		settings, err := NewAppSettingsStore(db).Get(ctx)
		if err != nil || settings.CountryDatabaseEnabled != tc.enabled || settings.GeoIPDBPath != tc.path {
			t.Fatalf("%s: got enabled %v, want %v (%v)", tc.name, settings.CountryDatabaseEnabled, tc.enabled, err)
		}
		services, err := NewServiceStore(db).List(ctx)
		if err != nil || len(services) != 1 || len(services[0].BlockedCountries) != len(tc.blocked) || services[0].BlockedASNs == nil {
			t.Fatalf("%s: got %+v, %v", tc.name, services, err)
		}
		ports, err := NewPortForwardStore(db).List(ctx)
		if err != nil || len(ports) != 1 || ports[0].BlockedASNs == nil {
			t.Fatalf("%s: got %+v, %v", tc.name, ports, err)
		}
	}
}

func TestUpgradeTurnsTheCountryDatabaseOnWhereItIsUsed(t *testing.T) {
	upgradeCountryDatabase(t, newMigrationTestDB(t))
}

func TestPostgresUpgradeTurnsTheCountryDatabaseOnWhereItIsUsed(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	upgradeCountryDatabase(t, db)
}
