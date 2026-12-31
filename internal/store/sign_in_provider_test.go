package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/secureconfig"
)

func TestTheSingleProviderBecomesTheFirstOne(t *testing.T) {
	providerSurvivesTheUpgrade(t, newMigrationTestDB(t))
}

func TestPostgresTheSingleProviderBecomesTheFirstOne(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	providerSurvivesTheUpgrade(t, db)
}

func providerSurvivesTheUpgrade(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	const key = "12345678901234567890123456789012"
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := rollbackList(ctx, db, migrations, migration0023.ID); err != nil {
		t.Fatal(err)
	}
	settings := NewAppSettingsStore(db)
	settings.SetDataEncryptionSecrets([]string{key})
	if err := settings.Upsert(ctx, &domain.AppSettings{
		FrontendBaseURL: "https://portlyn.example.com", OIDCEnabled: true, OIDCIssuerURL: "https://id.example.com/realms/home", OIDCClientID: "portlyn",
		OIDCClientSecret: "secret", OIDCRedirectURL: "https://portlyn.example.com/oidc/callback", OIDCProviderLabel: "Home", OIDCAllowEmailLinking: true,
		OIDCRequireVerifiedEmail: true, OIDCAdminRoleClaimPath: "groups", OIDCAdminRoleValue: "admins", OIDCAllowedEmailDomains: domain.JSONStringSlice{"example.com"},
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, user := range []struct {
		id            int
		provider, ref string
	}{{1, "oidc", "lena"}, {2, "local", ""}, {3, "oidc", "lena"}} {
		if err := db.Exec("INSERT INTO users (id, email, role, active, auth_provider, auth_provider_ref) VALUES (?, ?, 'viewer', ?, ?, ?)",
			user.id, string(rune('a'+user.id))+"@example.com", true, user.provider, user.ref).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO sessions (id, user_id, token_id, refresh_token_hash, expires_at, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			user.id, user.id, string(rune('a'+user.id)), string(rune('a'+user.id)), now.Add(time.Hour), now, now).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	providers := NewSignInProviderStore(db, []string{key})
	items, err := providers.List(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("%d providers, %v", len(items), err)
	}
	got := items[0]
	if got.Name != "Home" || got.Kind != domain.ProviderKindKeycloak || !got.Enabled || got.ClientSecret != "secret" || got.RedirectURL != "" ||
		got.Newcomers != domain.NewcomersDomains || !got.LinkByEmail || !got.RequireVerifiedEmail || got.GroupsClaim != "groups" || got.AdminValues[0] != "admins" {
		t.Fatalf("got %+v", got)
	}
	identity, err := providers.IdentityBySubject(ctx, got.ID, "lena")
	if err != nil || identity.UserID != 1 {
		t.Fatalf("the account that signed in before is not the one connected: %+v, %v", identity, err)
	}
	for id, want := range map[uint]bool{1: true, 2: false, 3: false} {
		session, err := NewSessionStore(db).GetByID(ctx, id)
		if err != nil || (session.ProviderID != nil) != want {
			t.Fatalf("session of user %d: %+v, %v", id, session, err)
		}
	}
}

func TestEnvironmentMakesTheFirstProviderOnlyOnce(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{DataEncryptionSecret: "12345678901234567890123456789012", OIDC: config.OIDCConfig{Enabled: true, IssuerURL: "https://id.example.com", ClientID: "portlyn", ClientSecret: "secret", RedirectURL: "https://old.example.com/oidc/callback"}}
	settings := NewAppSettingsStore(db)
	if err := settings.SeedDefaults(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	providers := NewSignInProviderStore(db, cfg.DataEncryptionSecrets())
	items, err := providers.List(ctx)
	if err != nil || len(items) != 1 || items[0].Name != "SSO" || !items[0].Enabled || items[0].Newcomers != domain.NewcomersEverybody || items[0].RedirectURL != cfg.OIDC.RedirectURL {
		t.Fatalf("got %+v, %v", items, err)
	}
	var raw domain.SignInProvider
	if err := db.First(&raw).Error; err != nil || !secureconfig.IsEncryptedValue(raw.ClientSecret) {
		t.Fatalf("the secret is stored as it is: %v", err)
	}
	if err := providers.Delete(ctx, items[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := settings.SeedDefaults(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if items, _ := providers.List(ctx); len(items) != 0 {
		t.Fatal("a deleted provider came back")
	}
}

func TestProviderOfAServiceStays(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	providers := NewSignInProviderStore(db, nil)
	item := &domain.SignInProvider{Name: "Home", Kind: domain.ProviderKindOther}
	if err := providers.Save(ctx, item); err != nil {
		t.Fatal(err)
	}
	group := &domain.ServiceGroup{Name: "Media", AccessMethod: domain.AccessMethodOIDCOnly, AccessMethodConfig: domain.JSONObject{"provider_ids": []uint{item.ID}}}
	if err := db.Create(group).Error; err != nil {
		t.Fatal(err)
	}
	if err := providers.Delete(ctx, item.ID); !errors.Is(err, ErrInUse) {
		t.Fatalf("got %v", err)
	}
}

func TestAddingAMemberByHandKeepsIt(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	user, group := &domain.User{Email: "lena@example.com"}, &domain.Group{Name: "Family"}
	if err := errors.Join(db.Create(user).Error, db.Create(group).Error); err != nil {
		t.Fatal(err)
	}
	provider := uint(4)
	if err := db.Create(&domain.GroupMembership{GroupID: group.ID, UserID: user.ID, ProviderID: &provider}).Error; err != nil {
		t.Fatal(err)
	}
	groups := NewGroupStore(db)
	if err := groups.AddMember(ctx, group.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	if ids, err := groups.ListGroupIDsByHand(ctx, user.ID); err != nil || len(ids) != 1 {
		t.Fatalf("got %v, %v", ids, err)
	}
}

func TestSecretsFromOldSettingsAreEncrypted(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&domain.SignInProvider{Name: "Home", ClientSecret: "secret"}).Error; err != nil {
		t.Fatal(err)
	}
	providers := NewSignInProviderStore(db, []string{"12345678901234567890123456789012"})
	for _, want := range []int{1, 0} {
		if updated, err := providers.EncryptSecrets(ctx); err != nil || updated != want {
			t.Fatalf("%d updated, want %d, %v", updated, want, err)
		}
	}
	var raw domain.SignInProvider
	if err := db.First(&raw).Error; err != nil || !secureconfig.IsEncryptedValue(raw.ClientSecret) {
		t.Fatalf("the secret is stored as it is: %v", err)
	}
	if item, err := providers.GetByID(ctx, raw.ID); err != nil || item.ClientSecret != "secret" {
		t.Fatalf("got %+v, %v", item, err)
	}
}

func TestAdminsWhoLoseTheRoleTogether(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	oneAdminStays(t, db)
}

func TestPostgresAdminsWhoLoseTheRoleTogether(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	oneAdminStays(t, db)
}

// Every sign-in was planned while there still were others.
func oneAdminStays(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	providers, users := NewSignInProviderStore(db, nil), NewUserStore(db)
	provider := &domain.SignInProvider{Name: "Home", Kind: domain.ProviderKindOther}
	if err := providers.Save(ctx, provider); err != nil {
		t.Fatal(err)
	}
	admins := make([]*domain.User, 6)
	for i := range admins {
		admins[i] = &domain.User{Email: string(rune('a'+i)) + "@example.com", Role: domain.RoleAdmin, Active: true}
		if err := users.Create(ctx, admins[i]); err != nil {
			t.Fatal(err)
		}
	}
	results := make(chan error, len(admins))
	for _, user := range admins {
		go func() {
			results <- providers.Apply(ctx, SignIn{User: user, Columns: map[string]any{"role": domain.RoleViewer}, Identity: domain.UserIdentity{ProviderID: provider.ID, Subject: user.Email}})
		}()
	}
	for range admins {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if count, err := users.CountActiveAdmins(ctx, nil); err != nil || count != 1 {
		t.Fatalf("%d admins are left, %v", count, err)
	}
}
