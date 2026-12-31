package store

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestSessionsSurviveTheUpgrade(t *testing.T) {
	sessionsSurviveTheUpgrade(t, newMigrationTestDB(t))
}

func TestPostgresSessionsSurviveTheUpgrade(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	sessionsSurviveTheUpgrade(t, db)
}

func sessionsSurviveTheUpgrade(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := rollbackList(ctx, db, migrations, "0009_session_previous_token"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := db.Exec("INSERT INTO users (id, email, role, active) VALUES (1, 'lena@example.com', 'viewer', ?)", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO sessions (id, user_id, token_id, refresh_token_hash, expires_at, created_at, updated_at) VALUES (7, 1, 'token', 'before', ?, ?, ?)", now.Add(time.Hour), now, now).Error; err != nil {
		t.Fatal(err)
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	sessions := NewSessionStore(db)
	session, err := sessions.GetByRefreshHash(ctx, "before")
	if err != nil || session.ID != 7 {
		t.Fatalf("the session is gone: %v", err)
	}
	session.TokenID, session.RefreshTokenHash, session.LastSeenAt = "next", "after", &now
	if err := sessions.Rotate(ctx, session, "before"); err != nil {
		t.Fatal(err)
	}
	if found, err := sessions.GetByPreviousRefreshHash(ctx, "before", now.Add(-time.Minute)); err != nil || found.ID != 7 {
		t.Fatalf("the replaced token is unknown: %v", err)
	}
	if _, err := sessions.GetByPreviousRefreshHash(ctx, "before", now.Add(time.Minute)); err == nil {
		t.Fatal("the replaced token is found for ever")
	}
}
