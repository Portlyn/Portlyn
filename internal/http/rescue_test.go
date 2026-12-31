package http

import (
	"net/http"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/auth/providertest"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func TestRescueLetsTheAdminBackIn(t *testing.T) {
	server := newServerBehindProxies(t)
	oldToken := loginAsAdmin(t, server, "admin@example.com", "Forgotten123!")
	ctx := t.Context()
	admin, err := server.users.GetByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.users.UpdateColumns(ctx, admin.ID, map[string]any{"mfa_enabled": true, "mfa_secret": "lost", "active": false}); err != nil {
		t.Fatal(err)
	}
	if err := server.db.Create(&domain.UserCredential{UserID: admin.ID, CredentialID: "lost key"}).Error; err != nil {
		t.Fatal(err)
	}
	settings, err := server.appSettings.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.LocalLoginDisabled = true
	if err := server.appSettings.Upsert(ctx, settings); err != nil {
		t.Fatal(err)
	}

	redeem := func(token, password string) int {
		request := apiRequest(t, server, "/api/v1/auth/rescue", `{"token":"`+token+`","password":"`+password+`"}`, nil)
		return serveThroughHub(t, server, "198.51.100.7:4000", request).Code
	}
	first, err := auth.NewRescueToken(ctx, server.loginTokens, admin)
	if err != nil {
		t.Fatal(err)
	}
	token, err := auth.NewRescueToken(ctx, server.loginTokens, admin)
	if err != nil {
		t.Fatal(err)
	}
	if redeem("WRONG", "NewPass123!") != http.StatusUnauthorized || redeem(first, "NewPass123!") != http.StatusUnauthorized {
		t.Fatal("a wrong or replaced link works")
	}
	if redeem(token, "short") != http.StatusBadRequest {
		t.Fatal("a short password works")
	}
	if code := redeem(token, "NewPass123!"); code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	if redeem(token, "Another123!") != http.StatusUnauthorized {
		t.Fatal("the link works twice")
	}

	after, err := server.users.GetByID(ctx, admin.ID)
	if err != nil || after.MFAEnabled || after.MFASecret != "" || !after.Active || auth.CheckPassword(after.PasswordHash, "NewPass123!") != nil {
		t.Fatalf("%+v %v", after, err)
	}
	if left, err := store.NewUserCredentialStore(server.db).ListByUser(ctx, admin.ID); err != nil || len(left) != 0 {
		t.Fatalf("%v %v", left, err)
	}
	if settings, err = server.appSettings.Get(ctx); err != nil || settings.LocalLoginDisabled {
		t.Fatalf("passwords are still turned off: %v", err)
	}
	me := apiRequest(t, server, "/api/v1/me", "", map[string]string{"Authorization": "Bearer " + oldToken})
	me.Method = http.MethodGet
	if answer := serveThroughHub(t, server, "198.51.100.7:4000", me); answer.Code != http.StatusUnauthorized {
		t.Fatalf("the earlier session goes on: %d", answer.Code)
	}
}

func TestRescueHelpsAnAdminWhoOnlyHadAProvider(t *testing.T) {
	server := newServerBehindProxies(t)
	ctx := t.Context()
	provider := providertest.New(t)
	settings := &domain.SignInProvider{Name: "Home", Kind: domain.ProviderKindOther, Enabled: true, IssuerURL: provider.URL, ClientID: providertest.ClientID, ClientSecret: providertest.ClientSecret, Newcomers: domain.NewcomersNobody}
	if err := server.auth.SignInProviders().Save(ctx, settings); err != nil {
		t.Fatal(err)
	}
	admin := &domain.User{Email: "lena@example.com", Role: domain.RoleAdmin, AwaitingApproval: true, AuthProvider: domain.AuthProviderOIDC, AuthProviderRef: "lena"}
	if err := server.users.Create(ctx, admin); err != nil {
		t.Fatal(err)
	}
	if err := server.users.UpdateColumns(ctx, admin.ID, map[string]any{"active": false}); err != nil {
		t.Fatal(err)
	}
	if err := server.auth.SignInProviders().Connect(ctx, &domain.UserIdentity{UserID: admin.ID, ProviderID: settings.ID, Subject: "lena"}); err != nil {
		t.Fatal(err)
	}
	token, err := auth.NewRescueToken(ctx, server.loginTokens, admin)
	if err != nil {
		t.Fatal(err)
	}
	rescue := apiRequest(t, server, "/api/v1/auth/rescue", `{"token":"`+token+`","password":"NewPass123!"}`, nil)
	if answer := serveThroughHub(t, server, "198.51.100.7:4000", rescue); answer.Code != http.StatusOK {
		t.Fatalf("%d %s", answer.Code, answer.Body)
	}
	login := apiRequest(t, server, "/api/v1/auth/login", `{"email":"lena@example.com","password":"NewPass123!"}`, nil)
	if answer := serveThroughHub(t, server, "198.51.100.7:4000", login); answer.Code != http.StatusOK {
		t.Fatalf("the new password: %d %s", answer.Code, answer.Body)
	}
	after, err := server.users.GetByID(ctx, admin.ID)
	if err != nil || !after.Active || after.AwaitingApproval {
		t.Fatalf("%+v %v", after, err)
	}
	if connected := server.auth.ConnectedProviders(ctx, admin.ID); len(connected) != 1 {
		t.Fatalf("the provider is disconnected: %v", connected)
	}
}

func TestRescueLinkEnds(t *testing.T) {
	server := newServerBehindProxies(t)
	loginAsAdmin(t, server, "admin@example.com", "Forgotten123!")
	ctx := t.Context()
	admin, err := server.users.GetByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	for name, spoil := range map[string]func() error{
		"after 15 minutes": func() error {
			return server.db.Model(&domain.LoginToken{}).Where("scope = ?", domain.LoginTokenScopeRescue).Update("expires_at", time.Now().Add(-time.Second)).Error
		},
		"when the account is no admin anymore": func() error {
			return server.users.UpdateColumns(ctx, admin.ID, map[string]any{"role": domain.RoleViewer})
		},
	} {
		token, err := auth.NewRescueToken(ctx, server.loginTokens, admin)
		if err != nil {
			t.Fatal(err)
		}
		if err := spoil(); err != nil {
			t.Fatal(err)
		}
		request := apiRequest(t, server, "/api/v1/auth/rescue", `{"token":"`+token+`","password":"NewPass123!"}`, nil)
		if answer := serveThroughHub(t, server, "198.51.100.7:4000", request); answer.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d", name, answer.Code)
		}
	}
	if after, err := server.users.GetByID(ctx, admin.ID); err != nil || auth.CheckPassword(after.PasswordHash, "Forgotten123!") != nil {
		t.Fatalf("the password changed: %v", err)
	}
}
