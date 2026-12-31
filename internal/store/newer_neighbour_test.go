package store

import (
	"context"
	"testing"

	"portlyn/internal/domain"
)

// A hub of a newer version may add columns while this one is running.
func TestPostgresNewColumnsDoNotDisturb(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	users := NewUserStore(db)
	user := domain.User{Email: "a@example.com", Role: domain.RoleViewer}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"", "ALTER TABLE users ADD COLUMN of_a_newer_version text", "ALTER TABLE users DROP COLUMN of_a_newer_version"} {
		if change != "" {
			if err := db.Exec(change).Error; err != nil {
				t.Fatal(err)
			}
		}
		if _, err := users.GetByID(ctx, user.ID); err != nil {
			t.Errorf("after %q: %v", change, err)
		}
	}
}
