package http

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/auth/providertest"
	"portlyn/internal/domain"
)

const peopleSetup = `
settings:
  local_login_disabled: true
  require_mfa_for_admins: true
  auth_texts:
    de: { login_title: Willkommen }
users:
  - email: ben@example.com
groups:
  - name: family
    members: [ben@example.com]
sign_in_providers:
  - name: Google
    kind: google
    client_id: portlyn
    client_secret: { env: TEST_SETUP_SSO }
    newcomers: domains
    email_domains: [example.com]
    approve_newcomers: true
  - name: Home
    kind: other
    issuer_url: https://id.example.com
    client_id: portlyn
    client_secret: { env: TEST_SETUP_SSO }
    link_by_email: true
    groups_claim: groups
    admin_values: [admins]
    group_mappings:
      - { group: family, values: [relatives] }
domains:
  - name: example.com
service_groups:
  - name: media
    default_access_policy:
      access_mode: restricted
      allowed_users: [ben@example.com]
services:
  - name: Films
    domain: example.com
    subdomain: films
    target_url: http://10.0.0.5:8096
    access_policy:
      access_mode: restricted
      allowed_users: [Ben@example.com, lena@example.com, later@example.com]
    access_method: oidc_only
    access_method_config:
      providers: [Home]
`

func newPeopleSetupServer(t *testing.T) (*Server, *domain.User) {
	t.Helper()
	server := newSetupTestServer(t)
	t.Setenv("TEST_SETUP_SSO", "sso-secret")
	lena := &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderOIDC, AuthProviderRef: "lena"}
	if err := server.users.Create(context.Background(), lena); err != nil {
		t.Fatal(err)
	}
	return server, lena
}

func TestSetupCoversPeopleAndProviders(t *testing.T) {
	ctx := context.Background()
	server, lena := newPeopleSetupServer(t)
	dry := applySetup(t, server, peopleSetup, SetupOptions{DryRun: true})
	result := applySetup(t, server, peopleSetup, SetupOptions{})
	if !result.Applied || setupWords(result) != setupWords(dry) || strings.Contains(setupWords(result), "sso-secret") {
		t.Fatalf("the dry run said\n%s\nbut it did\n%s", setupWords(dry), setupWords(result))
	}
	if !slices.Contains(result.Notes, "allowed_users: later@example.com is not a user yet") {
		t.Fatalf("notes %v", result.Notes)
	}
	settings, _ := server.appSettings.Get(ctx)
	if !settings.LocalLoginDisabled || settings.AuthTexts["de"]["login_title"] != "Willkommen" {
		t.Fatalf("settings %+v", settings)
	}
	providers, err := server.auth.SignInProviders().List(ctx)
	if err != nil || len(providers) != 2 || providers[0].IssuerURL != "https://accounts.google.com" || providers[1].ClientSecret != "sso-secret" {
		t.Fatalf("providers %+v, %v", providers, err)
	}
	home := providers[1]
	ben, _ := server.users.GetByEmail(ctx, "ben@example.com")
	group, _ := server.groups.List(ctx)
	if len(home.GroupMappings) != 1 || home.GroupMappings[0].GroupID != group[0].ID {
		t.Fatalf("mappings %+v", home.GroupMappings)
	}
	services, _ := server.services.List(ctx)
	films := services[0]
	if !slices.Equal(domain.ProviderIDs(films.AccessMethodConfig), []uint{home.ID}) || !slices.Contains(films.AllowedUsers, ben.ID) || !slices.Contains(films.AllowedUsers, lena.ID) || len(films.AllowedUsers) != 2 {
		t.Fatalf("access %v %v", films.AccessMethodConfig, films.AllowedUsers)
	}

	// Lena is only in the group while the provider says so.
	membership := &domain.GroupMembership{GroupID: group[0].ID, UserID: lena.ID, ProviderID: &home.ID}
	if err := server.db.Create(membership).Error; err != nil {
		t.Fatal(err)
	}
	if again := applySetup(t, server, peopleSetup, SetupOptions{}); again.Applied || len(again.Changes) != 0 {
		t.Fatalf("the same file changed something:\n%s", setupWords(again))
	}
	if members, _ := server.groups.ListMembers(ctx, group[0].ID); len(members) != 2 {
		t.Fatalf("members %+v", members)
	}

	exported, err := server.ExportSetup(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"local_login_disabled: true", "login_title: Willkommen", "client_secret: {env: HOME_CLIENT_SECRET}", "group: family", "- Home", "- lena@example.com"} {
		if !strings.Contains(string(exported), want) {
			t.Errorf("the export misses %q", want)
		}
	}
	for _, unwanted := range []string{"sso-secret", "provider_ids", "group_id", "oidc_enabled", "email: lena", "accounts.google.com", "later@"} {
		if strings.Contains(string(exported), unwanted) {
			t.Errorf("the export has %q", unwanted)
		}
	}
	if t.Failed() {
		t.Fatalf("%s", exported)
	}
	if same := applySetup(t, server, string(exported), SetupOptions{Prune: true}); len(same.Changes) != 0 {
		t.Fatalf("the export changes the hub it is from:\n%s", setupWords(same))
	}

	other, _ := newPeopleSetupServer(t)
	t.Setenv("HOME_CLIENT_SECRET", "sso-secret")
	t.Setenv("GOOGLE_CLIENT_SECRET", "sso-secret")
	applySetup(t, other, string(exported), SetupOptions{})
	if copied, err := other.ExportSetup(ctx, 0); err != nil || string(copied) != string(exported) {
		t.Fatalf("the copy differs (%v):\n%s\n%s", err, exported, copied)
	}
}

func TestSetupNeverOpensMoreThanItSays(t *testing.T) {
	server, _ := newPeopleSetupServer(t)
	for text, want := range map[string]string{
		"settings: { local_login_disabled: true }": "sign-in provider is enabled",
		"sign_in_providers:\n  - { name: Home, kind: other, issuer_url: 'https://id.example.com', client_id: x }":                                                          "client secret is required",
		"sign_in_providers:\n  - { name: Home, kind: other, issuer_url: 'http://169.254.169.254.nip.io/x?y', client_id: x, client_secret: y }":                             "the address has to look like",
		strings.Replace(peopleSetup, "providers: [Home]", "providers: [Gone]", 1):                                                                                          `sign-in provider "Gone" does not exist`,
		strings.Replace(peopleSetup, "providers: [Home]", "provider_ids: [1]", 1):                                                                                          `unknown field "provider_ids"`,
		strings.Replace(peopleSetup, "group: family", "group: nobody", 1):                                                                                                  `group "nobody" does not exist`,
		"domains: [{name: example.com}]\nservices:\n  - { name: A, domain: example.com, target_url: 'http://10.0.0.1', access_policy: { access_mode: x, nobody: [y] } }\n": "nobody",
	} {
		if problem := setupProblem(t, server, text); !strings.Contains(problem, want) {
			t.Errorf("missing %q in %q", want, problem)
		}
	}
	applySetup(t, server, peopleSetup, SetupOptions{})
	// The last provider holds the door open while passwords are off.
	if problem := setupProblem(t, server, "sign_in_providers:\n  - { name: Home, kind: other, issuer_url: 'https://id.example.com', client_id: portlyn, enabled: false }\n  - { name: Google, kind: google, client_id: portlyn, enabled: false }"); !strings.Contains(problem, "nobody could sign in") {
		t.Error(problem)
	}
	// Without the secret at hand, it must not go to another address.
	if problem := setupProblem(t, server, "sign_in_providers:\n  - { name: Home, kind: other, issuer_url: 'https://evil.example.com', client_id: portlyn }"); !strings.Contains(problem, "client secret again") {
		t.Error(problem)
	}
}

func TestTheFirstAdminIsNotMadeByAFile(t *testing.T) {
	ctx := context.Background()
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	const file = `
users:
  - { email: root@example.com, password: a-first-password, role: admin }
  - { email: ben@example.com, password: a-first-password }
groups:
  - { name: family, members: [ben@example.com] }
`
	stopped, err := NewSetupServer(server.cfg, server.logger, server.db)
	if err != nil {
		t.Fatal(err)
	}
	result := applySetup(t, stopped, file, SetupOptions{})
	if count, _ := server.users.Count(ctx); count != 0 {
		t.Fatal("an account from a file closed the setup link")
	}
	if groups, _ := server.groups.List(ctx); len(groups) != 1 || !slices.Contains(result.Notes, "user root@example.com is left out until the hub has its first admin") {
		t.Fatalf("groups %v, notes %v", groups, result.Notes)
	}
	addUser(t, server, "max@example.com", domain.RoleViewer)
	applySetup(t, stopped, file, SetupOptions{})
	if _, err := server.users.GetByEmail(ctx, "root@example.com"); err == nil {
		t.Fatal("the first admin came from a file")
	}
	addUser(t, server, "admin@example.com", domain.RoleAdmin)
	applySetup(t, stopped, file, SetupOptions{})
	if root, err := server.users.GetByEmail(ctx, "root@example.com"); err != nil || root.Role != domain.RoleAdmin || !root.MustChangePassword {
		t.Fatalf("%+v, %v", root, err)
	}
}

func TestSetupFileLocksPeopleAndProviders(t *testing.T) {
	ctx := context.Background()
	server, lena := newPeopleSetupServer(t)
	token := loginAsAdmin(t, server, "setup@example.com", "StrongPass123!")
	path := filepath.Join(t.TempDir(), "home.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(peopleSetup, "  require_mfa_for_admins: true\n", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if server.applySetupFile(ctx, path, nil).failed {
		t.Fatal(server.setup.problem)
	}
	services, _ := server.services.List(ctx)
	groups, _ := server.groups.List(ctx)
	providers, _ := server.auth.SignInProviders().List(ctx)
	films, home := itoa(services[0].ID), itoa(providers[1].ID)
	photos := restricted("Photos")
	photos.DomainID, photos.Subdomain = services[0].DomainID, "photos"
	if err := server.services.Create(ctx, &photos); err != nil {
		t.Fatal(err)
	}
	max, _ := addUser(t, server, "max@example.com", domain.RoleViewer)
	ask := func(service uint) string {
		request := &domain.AccessRequest{UserID: max.ID, ServiceID: service}
		if err := server.db.Create(request).Error; err != nil {
			t.Fatal(err)
		}
		return itoa(request.ID)
	}
	for _, call := range []struct {
		method, path, body string
		status             int
	}{
		{"PUT", "/services/" + films + "/people/" + itoa(max.ID), "", 409},
		{"DELETE", "/services/" + films + "/people/" + itoa(lena.ID), "", 409},
		{"PUT", "/services/" + itoa(photos.ID) + "/people/" + itoa(max.ID), "", 204},
		{"POST", "/access-requests/" + ask(services[0].ID) + "/allow", "", 409},
		{"POST", "/invitations", `{"email":"new@example.com","role":"viewer","service_ids":[` + films + `]}`, 409},
		{"POST", "/invitations", `{"email":"new@example.com","role":"viewer","group_ids":[` + itoa(groups[0].ID) + `]}`, 409},
		{"POST", "/invitations", `{"email":"new@example.com","role":"viewer","service_ids":[` + itoa(photos.ID) + `]}`, 201},
		{"PUT", "/sign-in-providers/" + home, `{"name":"Home"}`, 409},
		{"DELETE", "/sign-in-providers/" + home, "", 409},
		{"PATCH", "/settings/auth", `{"local_login_disabled":false}`, 409},
		{"PATCH", "/settings/auth", `{"auth_texts":{}}`, 409},
		{"PATCH", "/settings/auth", `{"auth_texts":{"de":{"login_title":"Willkommen"}}}`, 200},
	} {
		if status, body := setupCall(t, server, token, call.method, call.path, call.body); status != call.status || (status >= 400 && !strings.Contains(body, "from home.yaml")) {
			t.Errorf("%s %s: %d %s", call.method, call.path, status, body)
		}
	}
	ben, _ := server.users.GetByEmail(ctx, "ben@example.com")
	login, err := server.auth.CompletePasskeyLogin(ctx, ben.ID, auth.RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	if status, body := setupCall(t, server, login.Token, "POST", "/me/account-setup", `{"email":"other@example.com","password":"a-new-password"}`); status != 409 || !strings.Contains(body, "email_managed") {
		t.Errorf("another email: %d %s", status, body)
	}
	if status, body := setupCall(t, server, login.Token, "POST", "/me/account-setup", `{"email":"Ben@example.com","password":"a-new-password"}`); status != 200 {
		t.Errorf("the same email: %d %s", status, body)
	}
	if after, _ := server.services.GetByID(ctx, services[0].ID); slices.Contains(after.AllowedUsers, max.ID) || len(after.AllowedUsers) != 2 {
		t.Fatalf("access changed: %v", after.AllowedUsers)
	}
}

func TestSetupMovesTheDashboardAndKeepsTheOldAddressOpen(t *testing.T) {
	ctx := context.Background()
	server := newSetupTestServer(t)
	server.cfg.FrontendBaseURLDefault, server.cfg.AllowInsecureDevMode = true, false
	settings, _ := server.appSettings.Get(ctx)
	settings.FrontendBaseURL = "http://203.0.113.9"
	if err := server.appSettings.Upsert(ctx, settings); err != nil {
		t.Fatal(err)
	}
	server.ApplyDashboardAddress(ctx)
	const file = "settings: { frontend_base_url: 'https://portlyn.example.com' }"
	applySetup(t, server, file, SetupOptions{DryRun: true})
	if server.dashboardURL() != "http://203.0.113.9" {
		t.Fatal("a dry run moved the dashboard")
	}
	applySetup(t, server, file, SetupOptions{})
	settings, _ = server.appSettings.Get(ctx)
	if server.dashboardURL() != "https://portlyn.example.com" || settings.DashboardTemporaryHost != "203.0.113.9" {
		t.Fatalf("%s, still open at %q", server.dashboardURL(), settings.DashboardTemporaryHost)
	}
}

func TestSetupAsksNewProvidersAfterwards(t *testing.T) {
	ctx := context.Background()
	server := newSetupTestServer(t)
	provider := providertest.New(t)
	provider.Trailing = true
	file := "sign_in_providers:\n  - { name: Home, kind: other, issuer_url: '" + provider.URL + "', client_id: portlyn, client_secret: client-secret, allow_private_address: true, newcomers: everybody }\n" +
		"  - { name: Down, kind: other, issuer_url: 'http://127.0.0.1:1', client_id: x, client_secret: y, allow_private_address: true }\n"
	result := applySetup(t, server, file, SetupOptions{})
	if len(result.Notes) != 1 || !strings.HasPrefix(result.Notes[0], "sign-in provider Down: ") {
		t.Fatalf("notes %v", result.Notes)
	}
	providers, _ := server.auth.SignInProviders().List(ctx)
	if providers[0].IssuerURL != provider.URL+"/" {
		t.Fatalf("issuer %s", providers[0].IssuerURL)
	}
	if again := applySetup(t, server, file, SetupOptions{}); len(again.Changes) != 0 {
		t.Fatalf("changed again:\n%s", setupWords(again))
	}
	// The hub was stopped when the file was applied, so nobody asked the provider.
	if err := server.auth.SignInProviders().UpdateColumns(ctx, providers[0].ID, map[string]any{"issuer_url": provider.URL}); err != nil {
		t.Fatal(err)
	}
	code, body, session := throughProvider(t, server, provider, http.MethodGet, "/api/v1/auth/oidc/start?provider="+itoa(providers[0].ID), "")
	if code != http.StatusOK || session == "" {
		t.Fatalf("%d %s", code, body)
	}
}

func TestSetupOnAccountsOfAProvider(t *testing.T) {
	ctx := context.Background()
	server, lena := newPeopleSetupServer(t)
	if err := server.users.UpdateColumns(ctx, lena.ID, map[string]any{"active": false, "awaiting_approval": true}); err != nil {
		t.Fatal(err)
	}
	applySetup(t, server, "groups: [{name: family}]", SetupOptions{})
	if after, _ := server.users.GetByID(ctx, lena.ID); after.Active {
		t.Fatal("a file that does not name her let her in")
	}
	applySetup(t, server, "users: [{email: lena@example.com}]", SetupOptions{})
	if after, _ := server.users.GetByID(ctx, lena.ID); !after.Active || after.AwaitingApproval || after.PasswordHash != "" {
		t.Fatalf("%+v", after)
	}
	applySetup(t, server, "users: [{email: owner@example.com, role: admin}]", SetupOptions{Prune: true})
	if _, err := server.users.GetByID(ctx, lena.ID); err != nil {
		t.Fatalf("prune removed an account of a provider: %v", err)
	}
}
