package auth

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func sorted(ids []uint) []uint { return slices.Sorted(slices.Values(ids)) }

func testNow() time.Time { return time.Now().UTC() }

func (p *providerSetup) sessionOf(t *testing.T, user *domain.User) *http.Cookie {
	t.Helper()
	login, err := p.service.CompletePasskeyLogin(context.Background(), user.ID, RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: SessionCookieName, Value: login.Token}
}

func (p *providerSetup) testing(user *domain.User) starter {
	return func(w http.ResponseWriter, r *http.Request) (string, error) {
		return p.service.StartTest(w, r, p.settings, user.ID, true)
	}
}

func (p *providerSetup) connecting(user *domain.User) starter {
	return func(w http.ResponseWriter, r *http.Request) (string, error) {
		return p.service.StartConnect(w, r, p.settings, user.ID, true)
	}
}

func TestATestShowsWhatWouldHappenAndChangesNothing(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, domain.SignInProvider{LinkByEmail: true, GroupsClaim: "groups", AdminValues: domain.JSONStringSlice{"admins"}})
	p.settings.Enabled = false
	p.settings.GroupMappings = domain.GroupMappingList{{GroupID: p.group(t, "Family"), Values: domain.JSONStringSlice{"family"}}}
	p.save(t)
	admin := p.user(t, domain.User{Email: "root@example.com", Role: domain.RoleAdmin})
	session := p.sessionOf(t, admin)
	run := func() *SignInTest {
		t.Helper()
		code, state, browser := p.start(t, p.testing(admin))
		if _, err := p.finish(code, state, browser); !errors.Is(err, ErrOIDCStateRejected) {
			t.Fatalf("somebody without the session of the admin finished the test: %v", err)
		}
		answer, err := p.finish(code, state, browser, session)
		if err != nil || answer.Test == nil || answer.Login != nil {
			t.Fatalf("%+v, %v", answer, err)
		}
		return answer.Test
	}

	if got := run(); got.Outcome != OutcomeRefused || got.Reason != "no_account" || got.Claims["email"] != "lena@example.com" || got.Claims["nonce"] != nil {
		t.Fatalf("stranger: %+v", got)
	}
	lena := p.user(t, domain.User{Email: "lena@example.com"})
	p.Claims["groups"] = []string{"family", "admins"}
	if got := run(); got.Outcome != OutcomeConnects || got.Role != domain.RoleAdmin || got.RoleBefore != domain.RoleViewer || !reflect.DeepEqual(got.Groups, []string{"Family"}) {
		t.Fatalf("known address: %+v", got)
	}
	p.settings.Newcomers, p.settings.ApproveNewcomers = domain.NewcomersEverybody, true
	p.save(t)
	p.Claims["sub"], p.Claims["email"] = "max", "max@example.com"
	if got := run(); got.Outcome != OutcomeWaits {
		t.Fatalf("newcomer: %+v", got)
	}

	stored, err := p.users.GetByID(ctx, lena.ID)
	if err != nil || stored.Role != domain.RoleViewer {
		t.Fatalf("the test changed a role: %+v, %v", stored, err)
	}
	if count, _ := p.users.Count(ctx); count != 2 {
		t.Fatalf("the test created an account, there are %d", count)
	}
	if groups, _ := p.service.groups.ListGroupIDsForUser(ctx, lena.ID); len(groups) != 0 || len(p.service.ConnectedProviders(ctx, lena.ID)) != 0 {
		t.Fatal("the test connected an account or gave groups")
	}
	provider, err := p.service.SignInProviderByID(ctx, p.settings.ID)
	if err != nil || !reflect.DeepEqual(provider.SeenValues["groups"], []string{"admins", "family"}) || provider.LastTestResult != "ok" {
		t.Fatalf("seen values %v, %v", provider.SeenValues, err)
	}
	if _, err := p.service.StartSignIn(nil, requestWith(), p.settings.ID, "", true); !errors.Is(err, ErrOIDCDisabled) {
		t.Fatalf("a provider that is switched off lets people in: %v", err)
	}
}

func TestOnlyAdminsFinishATest(t *testing.T) {
	p := setUpProvider(t, everybody())
	viewer := p.user(t, domain.User{Email: "max@example.com"})
	code, state, browser := p.start(t, p.testing(viewer))
	if _, err := p.finish(code, state, browser, p.sessionOf(t, viewer)); !errors.Is(err, ErrOIDCStateRejected) {
		t.Fatalf("got %v", err)
	}
}

func TestConnectAndDisconnectTheOwnAccount(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, domain.SignInProvider{})
	max := p.user(t, domain.User{Email: "max@example.com", PasswordHash: "x"})
	other := p.user(t, domain.User{Email: "other@example.com", PasswordHash: "x"})
	connect := func(user, finisher *domain.User) error {
		t.Helper()
		code, state, browser := p.start(t, p.connecting(user))
		_, err := p.finish(code, state, browser, p.sessionOf(t, finisher))
		return err
	}
	if err := connect(max, other); !errors.Is(err, ErrOIDCStateRejected) {
		t.Fatalf("somebody else finished it: %v", err)
	}
	if err := connect(max, max); err != nil {
		t.Fatal(err)
	}
	if err := connect(other, other); !errors.Is(err, ErrIdentityTaken) {
		t.Fatalf("one person at the provider for two accounts: %v", err)
	}
	p.Claims["sub"] = "second"
	if err := connect(max, max); !errors.Is(err, ErrIdentityTaken) {
		t.Fatalf("two people at the provider for one account: %v", err)
	}
	p.Claims["sub"] = "lena"
	login := p.mustSignIn(t)
	if login.User.ID != max.ID {
		t.Fatalf("signed in as %s", login.User.Email)
	}

	if err := p.users.UpdateColumns(ctx, max.ID, map[string]any{"password_hash": ""}); err != nil {
		t.Fatal(err)
	}
	if err := p.service.Disconnect(ctx, max, p.settings.ID); !errors.Is(err, ErrLastSignIn) {
		t.Fatalf("the only way in was taken away: %v", err)
	}
	if err := p.users.UpdateColumns(ctx, max.ID, map[string]any{"password_hash": "x"}); err != nil {
		t.Fatal(err)
	}
	if err := p.service.Disconnect(ctx, max, p.settings.ID); err != nil {
		t.Fatal(err)
	}
	session, err := p.service.sessions.GetByID(ctx, login.Session.ID)
	if err != nil || session.ProviderID != nil {
		t.Fatalf("the session still counts as single sign-on: %+v, %v", session, err)
	}
	if _, err := p.signIn(t); !errors.Is(err, ErrOIDCNoAccount) {
		t.Fatalf("disconnected, but %v", err)
	}
}

func TestSigningOutOffersTheProvider(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, everybody())
	login := p.mustSignIn(t)
	out := p.service.SignOutAtProvider(ctx, login.Token, "")
	if out == nil || out.Name != "Home" || out.URL != p.URL+"/logout?client_id=portlyn" {
		t.Fatalf("got %+v", out)
	}
	if out := p.service.SignOutAtProvider(ctx, p.sessionOf(t, login.User).Value, ""); out != nil {
		t.Fatalf("a session with a passkey was sent to %+v", out)
	}
}

func TestDiscover(t *testing.T) {
	p := setUpProvider(t, everybody())
	p.Trailing = true
	ctx := context.Background()
	found := &domain.SignInProvider{Kind: domain.ProviderKindOther, IssuerURL: " " + p.URL + "/.well-known/openid-configuration"}
	if err := p.service.Discover(ctx, found); err != nil || found.IssuerURL != p.URL+"/" || found.EndSessionURL != p.URL+"/logout" {
		t.Fatalf("%+v, %v", found, err)
	}
	p.service.SetProviderHTTPClient(providerHTTPClient)
	for name, tt := range map[string]struct {
		provider domain.SignInProvider
		code     string
	}{
		"no address":        {domain.SignInProvider{Kind: domain.ProviderKindOther}, "provider_address_invalid"},
		"password in it":    {domain.SignInProvider{Kind: domain.ProviderKindOther, IssuerURL: "https://me:pw@id.example.com"}, "provider_address_invalid"},
		"private":           {domain.SignInProvider{Kind: domain.ProviderKindOther, IssuerURL: "http://10.1.2.3"}, "provider_private_address"},
		"this machine":      {domain.SignInProvider{Kind: domain.ProviderKindOther, IssuerURL: p.URL, AllowPrivateAddress: true}, "provider_address_invalid"},
		"microsoft for all": {domain.SignInProvider{Kind: domain.ProviderKindMicrosoft, IssuerURL: "https://login.microsoftonline.com/common/v2.0"}, "provider_address_invalid"},
	} {
		var problem *ProviderError
		if err := p.service.Discover(ctx, &tt.provider); !errors.As(err, &problem) || problem.Code != tt.code {
			t.Errorf("%s: %v", name, err)
		}
	}
	p.service.SetProviderHTTPClient(func(bool) *http.Client { return p.Client() })
	var problem *ProviderError
	if err := p.service.Discover(ctx, &domain.SignInProvider{Kind: domain.ProviderKindKeycloak, IssuerURL: p.URL + "/realms/nope"}); !errors.As(err, &problem) || problem.Code != "provider_no_discovery" {
		t.Errorf("wrong path: %v", err)
	}
}

func TestAWrongSecretIsExplained(t *testing.T) {
	p := setUpProvider(t, everybody())
	p.settings.ClientSecret = "typo"
	p.save(t)
	_, err := p.signIn(t)
	var problem *ProviderError
	if !errors.As(err, &problem) || problem.Code != "provider_client_refused" {
		t.Fatalf("got %v", err)
	}
}

func TestSignInWithUserInfo(t *testing.T) {
	p := setUpProvider(t, everybody())
	p.UserInfo = p.Claims
	p.Claims = map[string]any{"sub": "lena"}
	if user := p.mustSignIn(t).User; user.Email != "lena@example.com" || user.DisplayName != "Lena" {
		t.Fatalf("got %+v", user)
	}
	p.UserInfo = map[string]any{"sub": "max", "email": "max@example.com", "email_verified": true}
	if _, err := p.signIn(t); err == nil {
		t.Fatal("took the user info of somebody else")
	}
}

func TestSignInWithGitHub(t *testing.T) {
	settings := everybody()
	settings.Kind = domain.ProviderKindGitHub
	p := setUpProvider(t, settings)
	p.GitHub = map[string]any{
		"/user": map[string]any{"id": 583231, "login": "octocat", "name": "Octo"},
		"/user/emails": []any{map[string]any{"email": "old@example.com", "verified": true}, map[string]any{"email": "evil@example.com", "primary": false, "verified": false},
			map[string]any{"email": "Octo@example.com", "primary": true, "verified": true}},
		"/user/orgs":  []any{map[string]any{"login": "acme"}},
		"/user/teams": []any{map[string]any{"slug": "ops", "organization": map[string]any{"login": "acme"}}},
	}
	user := p.mustSignIn(t).User
	if user.Email != "octo@example.com" || user.Username != "octocat" || strings.Contains(p.Scopes, "read:org") {
		t.Fatalf("got %+v with %s", user, p.Scopes)
	}
	if _, err := p.service.signInProviders.IdentityBySubject(context.Background(), p.settings.ID, "583231"); err != nil {
		t.Fatalf("the account is not tied to the ID, which never changes: %v", err)
	}
	p.settings.GroupsClaim, p.settings.AdminValues = "groups", domain.JSONStringSlice{"acme/ops"}
	p.save(t)
	if user := p.mustSignIn(t).User; user.Role != domain.RoleAdmin {
		t.Fatalf("the team gave no rights: %+v", user)
	}
}

func TestDeletedProviderTakesBackWhatItGave(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, everybody())
	family := p.group(t, "Family")
	p.settings.GroupsClaim, p.settings.GroupMappings = "groups", domain.GroupMappingList{{GroupID: family, Values: domain.JSONStringSlice{"family"}}}
	p.save(t)
	p.Claims["groups"] = []string{"family"}
	login := p.mustSignIn(t)
	if err := p.service.signInProviders.Delete(ctx, p.settings.ID); err != nil {
		t.Fatal(err)
	}
	groups, _ := p.service.groups.ListGroupIDsForUser(ctx, login.User.ID)
	session, err := p.service.sessions.GetByID(ctx, login.Session.ID)
	if err != nil || len(groups) != 0 || session.ProviderID != nil {
		t.Fatalf("groups %v, session %+v, %v", groups, session, err)
	}
	if err := p.service.signInProviders.Delete(ctx, p.settings.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("got %v", err)
	}
}
