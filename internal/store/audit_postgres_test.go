package store

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestPostgresKeepsTheAuditChain(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	key := []byte("test-key")

	old := domain.AuditLog{Action: "login", Details: `{"a": 1, "b":"ü"}`, Timestamp: time.Date(2026, 10, 1, 12, 0, 0, 123456789, time.UTC)}
	old.Hash = computeAuditHash(key, "", &old)
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}

	hubs := []*AuditStore{NewAuditStore(db, key), NewAuditStore(db, key)}
	var writers sync.WaitGroup
	for i := range 40 {
		writers.Go(func() {
			items := []domain.AuditLog{{Action: "proxy_access", Timestamp: time.Now()}, {
				Action: "proxy_access", Timestamp: time.Now(), Path: "/a\x00b\xff",
				Host: strings.Repeat("h", 3000), UserAgent: strings.Repeat("ü", 3000), RequestID: strings.Repeat("r", 3000), Method: strings.Repeat("M", 40),
			}}
			if err := hubs[i%2].CreateBatch(ctx, items); err != nil {
				t.Error(err)
			}
		})
	}
	writers.Wait()
	result, err := hubs[0].VerifyChain(ctx)
	if err != nil || result.Verified != 81 {
		t.Fatalf("%+v %v", result, err)
	}
}
