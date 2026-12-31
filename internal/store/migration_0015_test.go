package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestLinksOfEarlierVersionsStay(t *testing.T) {
	db := newMigrationTestDB(t)
	addLinkOfEarlierVersion(t, db)
	checkLinksOfEarlierVersions(t, db)
}

func TestPostgresLinksOfEarlierVersionsStay(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	addLinkOfEarlierVersion(t, db)
	checkLinksOfEarlierVersions(t, newPostgresTestDB(t))
}

func addLinkOfEarlierVersion(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{migration0023.ID, sharedLinksMigration.ID} {
		if err := Rollback(ctx, db, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		`INSERT INTO domains (name, type) VALUES ('example.com', 'root')`,
		`INSERT INTO services (name, domain_id, path, target_url, tls_mode) VALUES ('photos', 1, '/', 'http://10.0.0.5', 'offload')`,
		`INSERT INTO login_tokens (email, token, scope, service_id, expires_at) VALUES ('guest', 'abc', 'magic_link', 1, '2099-01-01 00:00:00')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func checkLinksOfEarlierVersions(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var links []domain.SharedLink
	if err := db.Find(&links).Error; err != nil || len(links) != 1 || links[0].Name != "guest" || links[0].MaxUses != 1 {
		t.Fatalf("%+v %v", links, err)
	}
}
