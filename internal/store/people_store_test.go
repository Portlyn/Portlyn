package store

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestPeopleArriveWithTheUpgrade(t *testing.T) {
	peopleArriveWithTheUpgrade(t, newMigrationTestDB(t))
}

func TestPostgresPeopleArriveWithTheUpgrade(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	peopleArriveWithTheUpgrade(t, db)
}

func peopleArriveWithTheUpgrade(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := rollbackList(ctx, db, migrations, "0016_people"); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable("invitations") || db.Migrator().HasColumn(&domain.Service{}, "allowed_users") {
		t.Fatal("the way back leaves something behind")
	}
	for _, statement := range []string{
		"INSERT INTO users (id, email, role, active) VALUES (1, 'lena@example.com', 'viewer', true)",
		"INSERT INTO domains (id, name, type) VALUES (1, 'example.com', 'root')",
		"INSERT INTO services (id, name, domain_id, target_url, tls_mode) VALUES (4, 'Photos', 1, 'http://10.0.0.1', 'offload')",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	services, users := NewServiceStore(db), NewUserStore(db)
	photos, err := services.GetByID(ctx, 4)
	if err != nil || len(photos.AllowedUsers) != 0 {
		t.Fatalf("somebody got in with the upgrade: %v, %v", photos, err)
	}
	for _, allowed := range []bool{true, true, false, true} {
		if _, err := services.SetPerson(ctx, 4, 1, allowed); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := services.SetPerson(ctx, 5, 1, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing service: %v", err)
	}
	if photos, err = services.GetByID(ctx, 4); err != nil || !slices.Equal(photos.AllowedUsers, domain.JSONUintSlice{1}) {
		t.Fatalf("%v, %v", photos.AllowedUsers, err)
	}
	if err := users.Delete(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if photos, err = services.GetByID(ctx, 4); err != nil || len(photos.AllowedUsers) != 0 {
		t.Fatalf("a deleted user is still named: %v, %v", photos.AllowedUsers, err)
	}
	onlyOneAccepts(t, db)
}

func onlyOneAccepts(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx, now := context.Background(), time.Now()
	store := NewInvitationStore(db)
	invitation := &domain.Invitation{Name: "Lena", Role: domain.RoleViewer, ServiceIDs: domain.JSONUintSlice{4}, TokenHash: "hash", ExpiresAt: now.Add(time.Hour)}
	if err := store.Create(ctx, invitation, now); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&domain.Service{}).Where("id = ?", 4).Update("access_mode", domain.AccessModeRestricted).Error; err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	results := make([]error, 6)
	for i := range results {
		wait.Go(func() {
			user := &domain.User{Email: string(rune('a'+i)) + "@example.com", Role: domain.RoleViewer, Active: true}
			results[i] = store.Accept(ctx, invitation, user, nil, now)
		})
	}
	wait.Wait()
	accepted := 0
	for _, err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, ErrNotFound) {
			t.Error(err)
		}
	}
	users, err := NewUserStore(db).List(ctx)
	if err != nil || accepted != 1 || len(users) != 1 {
		t.Fatalf("%d accepted, %d accounts, %v", accepted, len(users), err)
	}
	photos, err := NewServiceStore(db).GetByID(ctx, 4)
	if err != nil || !slices.Equal(photos.AllowedUsers, domain.JSONUintSlice{users[0].ID}) {
		t.Fatalf("%v, %v", photos.AllowedUsers, err)
	}
}

func TestAFailedAcceptKeepsTheInvitation(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, db, &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true})
	store := NewInvitationStore(db)
	invitation := &domain.Invitation{Name: "Lena", Role: domain.RoleViewer, TokenHash: "hash", ExpiresAt: now.Add(time.Hour)}
	if err := store.Create(ctx, invitation, now); err != nil {
		t.Fatal(err)
	}
	if err := store.Accept(ctx, invitation, &domain.User{Email: "Lena@example.com"}, nil, now); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := store.GetOpen(ctx, "hash", now); err != nil {
		t.Fatalf("the link is used up: %v", err)
	}
	if _, err := store.GetOpen(ctx, "hash", now.Add(2*time.Hour)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the link never ends: %v", err)
	}
}

func TestPostgresRequestsOfOnePersonStayWithinTheLimit(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	ctx, now := context.Background(), time.Now()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	user := &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true}
	mustCreate(t, db, user)
	store := NewAccessRequestStore(db)
	var wait sync.WaitGroup
	for i := range 40 {
		wait.Go(func() {
			if _, _, err := store.Ask(ctx, user.ID, uint(i/2+1), now); err != nil && !errors.Is(err, ErrTooManyRequests) {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	open, err := store.ListOpen(ctx)
	if err != nil || len(open) != maxOpenAccessRequests {
		t.Fatalf("%d open requests, %v", len(open), err)
	}
}
