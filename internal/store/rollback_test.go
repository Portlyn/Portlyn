package store

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func indexesOf(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	query := "SELECT name FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL ORDER BY name"
	if db.Dialector.Name() == "postgres" {
		query = "SELECT indexname FROM pg_indexes WHERE schemaname = 'public' ORDER BY indexname"
	}
	var names []string
	if err := db.Raw(query).Scan(&names).Error; err != nil {
		t.Fatal(err)
	}
	return names
}

func rollBackAndUpAgain(t *testing.T, db *gorm.DB) {
	t.Helper()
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
	user := domain.User{Email: "lena@example.com", PasswordHash: "x", Role: domain.RoleViewer, Active: true}
	mustCreate(t, db, &user)
	mustCreate(t, db, &domain.Session{UserID: user.ID, ExpiresAt: time.Now().Add(time.Hour)})
	mustCreate(t, db, &domain.ServiceKey{ServiceID: service.ID, Name: "phone", CreatedAt: time.Now()})
	before := indexesOf(t, db)

	rows := func(tables ...string) map[string]int64 {
		counts := map[string]int64{}
		for _, table := range tables {
			var count int64
			if err := db.Table(table).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			counts[table] = count
		}
		return counts
	}
	for _, migration := range slices.Backward(migrations) {
		if migration.ID == "0001_baseline_schema" {
			break
		}
		if migration.ID == serviceKeysMigration.ID && rows("service_keys")["service_keys"] != 1 {
			t.Error("the key of the service went with a column")
		}
		if err := Rollback(ctx, db, migration.ID); err != nil {
			t.Fatalf("down %s: %v", migration.ID, err)
		}
	}
	want := map[string]int64{"users": 1, "sessions": 1, "services": 1, "service_group_memberships": 1}
	if got := rows(slices.Collect(maps.Keys(want))...); !maps.Equal(got, want) {
		t.Errorf("after the way down there are %v", got)
	}
	// PostgreSQL refuses a statement it prepared for other columns.
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxIdleConns(0)
	sqlDB.SetMaxIdleConns(1)
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if after := indexesOf(t, db); !slices.Equal(before, after) {
		t.Errorf("indexes before %v\nafter %v", before, after)
	}
}

func TestEveryStepDownKeepsRowsAndIndexes(t *testing.T) {
	rollBackAndUpAgain(t, newMigrationTestDB(t))
}

func TestPostgresEveryStepDownKeepsRowsAndIndexes(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	rollBackAndUpAgain(t, db)
}
