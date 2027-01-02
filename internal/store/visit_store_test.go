package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestSharedLinksAndVisits(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	checkSharedLinksAndVisits(t, db)
}

func TestPostgresSharedLinksAndVisits(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	checkSharedLinksAndVisits(t, db)
}

func checkSharedLinksAndVisits(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	visits := NewVisitStore(db)
	now := time.Now().UTC()
	serviceID, userID := fillDatabase(t, db)
	visit := func(id string, more domain.Visit) *domain.Visit {
		more.ID, more.ServiceID, more.FirstSeenAt, more.LastSeenAt = id, serviceID, now, now
		if more.ExpiresAt.IsZero() {
			more.ExpiresAt = now.Add(time.Hour)
		}
		return &more
	}
	in := func(at time.Time) string {
		found, err := visits.List(ctx, serviceID, 100, at)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(found))
		for _, item := range found {
			ids = append(ids, item.ID)
		}
		return strings.Join(ids, " ")
	}

	link := &domain.SharedLink{ServiceID: serviceID, Name: "Party", TokenHash: hashLoginToken("secret"), MaxUses: 3}
	if err := visits.CreateLink(ctx, link); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make([]error, 8)
	for i := range results {
		wg.Go(func() {
			results[i] = visits.UseLink(ctx, link.ID, visit("guest"+string(rune('a'+i)), domain.Visit{Method: domain.VisitMethodLink, LinkID: &link.ID}), now)
		})
	}
	wg.Wait()
	entered := 0
	for _, err := range results {
		if err == nil {
			entered++
		} else if !errors.Is(err, ErrAlreadyUsed) {
			t.Fatal(err)
		}
	}
	if entered != 3 || len(strings.Fields(in(now))) != 3 {
		t.Fatalf("%d got in with a link for three, %q are listed", entered, in(now))
	}
	if found, err := visits.LinkByToken(ctx, serviceID, "secret", now); err != nil || found.Uses != 3 || found.LastUsedAt == nil {
		t.Fatalf("%+v, %v", found, err)
	}
	if _, err := visits.EndLink(ctx, serviceID+1, link.ID, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a link was ended through another service: %v", err)
	}
	if _, err := visits.EndLink(ctx, serviceID, link.ID, now); err != nil {
		t.Fatal(err)
	}
	if links, err := visits.Links(ctx, serviceID, now); err != nil || len(links) != 0 || in(now) != "" {
		t.Fatalf("still there after the end: %v, %q, %v", links, in(now), err)
	}

	session := &domain.Session{UserID: userID, TokenID: "t", RefreshTokenHash: "r", ExpiresAt: now.Add(time.Hour)}
	mustCreate(t, db, session)
	account := domain.Visit{Method: domain.VisitMethodAccount, SessionID: &session.ID, UserID: &userID, RemoteAddr: "203.0.113.5"}
	for _, start := range []*domain.Visit{visit("short", domain.Visit{ExpiresAt: now.Add(time.Minute)}), visit("pin", domain.Visit{Method: domain.AccessMethodPIN})} {
		if err := visits.Start(ctx, start); err != nil {
			t.Fatal(err)
		}
	}
	for _, seen := range []struct {
		after time.Duration
		addr  string
		want  string
	}{{0, "203.0.113.5", "203.0.113.5"}, {59 * time.Second, "203.0.113.6", "203.0.113.5"}, {time.Minute, "203.0.113.7", "203.0.113.7"}} {
		again := visit("account", account)
		again.RemoteAddr, again.LastSeenAt = seen.addr, now.Add(seen.after)
		if err := visits.StartOrSee(ctx, again); err != nil {
			t.Fatal(err)
		}
		if stored, err := visits.Get(ctx, serviceID, "account", now); err != nil || stored.RemoteAddr != seen.want || !stored.FirstSeenAt.Round(time.Millisecond).Equal(now.Round(time.Millisecond)) {
			t.Fatalf("after %s: %+v, %v", seen.after, stored, err)
		}
	}
	for _, seen := range []struct {
		after time.Duration
		want  string
	}{{30 * time.Second, ""}, {2 * time.Minute, "DE"}} {
		if err := visits.Seen(ctx, "pin", "203.0.113.9", "DE", now.Add(seen.after)); err != nil {
			t.Fatal(err)
		}
		if stored, err := visits.Get(ctx, serviceID, "pin", now); err != nil || stored.Country != seen.want {
			t.Fatalf("after %s: %+v, %v", seen.after, stored, err)
		}
	}
	if got := in(now.Add(30 * time.Second)); len(strings.Fields(got)) != 3 {
		t.Fatalf("got %q", got)
	}
	remaining, err := visits.Remaining(ctx, []string{"guesta", "short", "pin", "account", "unknown"}, now.Add(2*time.Minute))
	if err != nil || len(remaining) != 2 {
		t.Fatalf("got %v, %v", remaining, err)
	}
	if err := NewSessionStore(db).Revoke(ctx, session.ID, now); err != nil {
		t.Fatal(err)
	}
	if got := in(now.Add(2 * time.Minute)); got != "pin" {
		t.Fatalf("a visit goes on without its session: %q", got)
	}

	if err := visits.Clean(ctx, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	var links, rows int64
	if err := errors.Join(db.Model(&domain.SharedLink{}).Count(&links).Error, db.Model(&domain.Visit{}).Count(&rows).Error); err != nil || links != 0 || rows != 1 {
		t.Fatalf("%d links and %d visits are left, %v", links, rows, err)
	}
	mustCreate(t, db, &domain.SharedLink{ServiceID: serviceID, TokenHash: "open"})
	if err := NewServiceStore(db).Delete(ctx, serviceID); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(db.Model(&domain.SharedLink{}).Count(&links).Error, db.Model(&domain.Visit{}).Count(&rows).Error); err != nil || links != 0 || rows != 0 {
		t.Fatalf("the service is gone, %d links and %d visits are left, %v", links, rows, err)
	}
}

func TestLinksOfEarlierVersionsMoveOn(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	before := make([]Migration, 0, len(migrations))
	for _, migration := range migrations {
		if migration.ID < sharedLinksMigration.ID {
			before = append(before, migration)
		}
	}
	if err := migrateList(ctx, db, before); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	service := uint(7)
	for token, item := range map[string]domain.LoginToken{
		"open":    {ServiceID: &service, Email: "lena", ExpiresAt: now.Add(time.Hour)},
		"used":    {ServiceID: &service, ExpiresAt: now.Add(time.Hour), UsedAt: &now},
		"expired": {ServiceID: &service, ExpiresAt: now.Add(-time.Hour)},
	} {
		item.Token, item.Scope = hashLoginToken(token), domain.LoginTokenScopeMagicLink
		mustCreate(t, db, &item)
	}
	mustCreate(t, db, &domain.LoginToken{Token: hashLoginToken("code"), Scope: domain.LoginTokenScopeAccountLogin, ExpiresAt: now.Add(time.Hour)})
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	visits := NewVisitStore(db)
	link, err := visits.LinkByToken(ctx, service, "open", now)
	if err != nil || link.MaxUses != 1 || link.Uses != 0 || link.Name != "lena" || !link.ExpiresAt.After(now.Add(59*time.Minute)) || link.ExpiresAt.After(now.Add(61*time.Minute)) {
		t.Fatalf("%+v, %v", link, err)
	}
	if links, err := visits.Links(ctx, service, now); err != nil || len(links) != 1 {
		t.Fatalf("%v, %v", links, err)
	}
	var tokens int64
	if err := db.Model(&domain.LoginToken{}).Count(&tokens).Error; err != nil || tokens != 1 {
		t.Fatalf("%d login tokens are left, %v", tokens, err)
	}
	if err := Rollback(ctx, db, sharedLinksMigration.ID); err != nil {
		t.Fatal(err)
	}
}
