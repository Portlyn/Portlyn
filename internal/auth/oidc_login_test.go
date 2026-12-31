package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/access"
	"portlyn/internal/auth/providertest"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type providerSetup struct {
	*providertest.Provider
	service  *Service
	users    *store.UserStore
	db       *gorm.DB
	settings *domain.SignInProvider
}

func setUpProvider(t *testing.T, settings domain.SignInProvider) *providerSetup {
	t.Helper()
	service, users, db := newServiceWithDatabase(t)
	service.fallbackFrontendBaseURL = "https://portlyn.example.com"
	service.fallbackOIDC.ManageRoles = true
	p := &providerSetup{Provider: providertest.New(t), service: service, users: users, db: db, settings: &settings}
	settings.Name, settings.Enabled, settings.IssuerURL = "Home", true, p.URL
	settings.ClientID, settings.ClientSecret = providertest.ClientID, providertest.ClientSecret
	if settings.Kind == "" {
		settings.Kind = domain.ProviderKindOther
	}
	p.save(t)
	return p
}

func (p *providerSetup) save(t *testing.T) {
	t.Helper()
	if err := p.service.signInProviders.Save(context.Background(), p.settings); err != nil {
		t.Fatal(err)
	}
}

func (p *providerSetup) user(t *testing.T, user domain.User) *domain.User {
	t.Helper()
	user.Active = true
	if user.Role == "" {
		user.Role = domain.RoleViewer
	}
	if user.AuthProvider == "" {
		user.AuthProvider = domain.AuthProviderLocal
	}
	if err := p.users.Create(context.Background(), &user); err != nil {
		t.Fatal(err)
	}
	return &user
}

func (p *providerSetup) group(t *testing.T, name string) uint {
	t.Helper()
	group := &domain.Group{Name: name}
	if err := p.service.groups.Create(context.Background(), group); err != nil {
		t.Fatal(err)
	}
	return group.ID
}

type starter func(w http.ResponseWriter, r *http.Request) (string, error)

func (p *providerSetup) signingIn(w http.ResponseWriter, r *http.Request) (string, error) {
	return p.service.StartSignIn(w, r, p.settings.ID, "/services", true)
}

func (p *providerSetup) start(t *testing.T, begin starter, cookies ...*http.Cookie) (code, state string, browser *http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	address, err := begin(rec, requestWith(cookies...))
	if err != nil {
		t.Fatal(err)
	}
	code, state = p.Visit(t, address)
	return code, state, rec.Result().Cookies()[0]
}

func requestWith(cookies ...*http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/callback", nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	return req
}

func (p *providerSetup) finish(code, state string, cookies ...*http.Cookie) (*ProviderAnswer, error) {
	return p.service.FinishSignIn(requestWith(cookies...), code, state, RequestMetadata{RemoteAddr: "203.0.113.5", UserAgent: "Firefox"}, true)
}

func (p *providerSetup) signIn(t *testing.T) (*LoginResult, error) {
	t.Helper()
	code, state, browser := p.start(t, p.signingIn)
	answer, err := p.finish(code, state, browser)
	return answer.Login, err
}

func (p *providerSetup) mustSignIn(t *testing.T) *LoginResult {
	t.Helper()
	result, err := p.signIn(t)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func everybody() domain.SignInProvider {
	return domain.SignInProvider{Newcomers: domain.NewcomersEverybody, RequireVerifiedEmail: true}
}

func TestSingleSignOnBelongsToTheBrowserThatStartedIt(t *testing.T) {
	p := setUpProvider(t, everybody())
	_, _, victim := p.start(t, p.signingIn)
	code, state, cookie := p.start(t, p.signingIn)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Name != "__Host-portlyn_oidc" || cookie.Path != "/" || cookie.Domain != "" {
		t.Fatalf("unsafe cookie: %+v", cookie)
	}
	if _, err := p.finish(code, state); !errors.Is(err, ErrOIDCStateRejected) {
		t.Fatalf("a browser without the cookie: %v", err)
	}
	if _, err := p.finish(code, state, victim); !errors.Is(err, ErrOIDCStateRejected) {
		t.Fatalf("a browser with a sign-in of its own: %v", err)
	}
	answer, err := p.finish(code, state, cookie)
	if err != nil {
		t.Fatal(err)
	}
	session := answer.Login.Session
	if session.RemoteAddr != "203.0.113.5" || session.UserAgent != "Firefox" || session.ProviderID == nil || *session.ProviderID != p.settings.ID {
		t.Fatalf("incomplete session: %+v", session)
	}
}

func TestSingleSignOnWorksInTwoTabs(t *testing.T) {
	p := setUpProvider(t, everybody())
	_, first, cookie := p.start(t, p.signingIn)
	code, second, renewed := p.start(t, p.signingIn, cookie)
	if cookie.Value != renewed.Value {
		t.Fatal("the second tab took the sign-in away from the first one")
	}
	if _, err := parseState(first, renewed.Value, p.service.oidcStateSecret); err != nil {
		t.Fatal(err)
	}
	if _, err := p.finish(code, second, renewed); err != nil {
		t.Fatal(err)
	}
}

func TestWhoGetsAnAccount(t *testing.T) {
	cases := map[string]struct {
		settings domain.SignInProvider
		claims   map[string]any
		want     error
	}{
		"nobody":               {settings: domain.SignInProvider{Newcomers: domain.NewcomersNobody}, want: ErrOIDCNoAccount},
		"unknown rule":         {settings: domain.SignInProvider{}, want: ErrOIDCNoAccount},
		"everybody":            {settings: everybody()},
		"own domain":           {settings: domain.SignInProvider{Newcomers: domain.NewcomersDomains, EmailDomains: domain.JSONStringSlice{"example.com"}}},
		"other domain":         {settings: domain.SignInProvider{Newcomers: domain.NewcomersDomains, EmailDomains: domain.JSONStringSlice{"example.org"}}, want: ErrOIDCEmailBlocked},
		"domain without email": {settings: domain.SignInProvider{Newcomers: domain.NewcomersDomains, EmailDomains: domain.JSONStringSlice{"example.com"}}, claims: map[string]any{"email": ""}, want: ErrOIDCEmailBlocked},
		"no email":             {settings: domain.SignInProvider{Newcomers: domain.NewcomersEverybody}, claims: map[string]any{"email": ""}, want: ErrOIDCNoEmail},
		"not verified":         {settings: everybody(), claims: map[string]any{"email_verified": false}, want: ErrOIDCEmailUnverified},
		"verified as a text":   {settings: everybody(), claims: map[string]any{"email_verified": "true"}},
		"waits":                {settings: domain.SignInProvider{Newcomers: domain.NewcomersEverybody, ApproveNewcomers: true}, want: ErrAwaitingApproval},
	}
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			p := setUpProvider(t, tt.settings)
			for claim, value := range tt.claims {
				p.Claims[claim] = value
			}
			if _, err := p.signIn(t); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			user, err := p.users.GetByEmail(context.Background(), "lena@example.com")
			switch {
			case tt.want == nil && (err != nil || !user.Active || user.AwaitingApproval || user.Role != domain.RoleViewer):
				t.Fatalf("account %+v, %v", user, err)
			case errors.Is(tt.want, ErrAwaitingApproval) && (err != nil || user.Active || !user.AwaitingApproval):
				t.Fatalf("account that waits: %+v, %v", user, err)
			case tt.want != nil && !errors.Is(tt.want, ErrAwaitingApproval) && err == nil:
				t.Fatalf("refused, but there is an account: %+v", user)
			}
			if errors.Is(tt.want, ErrAwaitingApproval) {
				if _, err := p.signIn(t); !errors.Is(err, ErrAwaitingApproval) {
					t.Fatalf("second try: %v", err)
				}
			}
		})
	}
}

func TestExistingAccountsAreOnlyTakenOverWhenAllowed(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		link, verified bool
		want           error
	}{
		"allowed":      {link: true, verified: true},
		"not allowed":  {verified: true, want: ErrOIDCLinkDenied},
		"not verified": {link: true, want: ErrOIDCLinkDenied},
	} {
		t.Run(name, func(t *testing.T) {
			p := setUpProvider(t, domain.SignInProvider{Newcomers: domain.NewcomersEverybody, LinkByEmail: tt.link})
			p.Claims["email_verified"] = tt.verified
			lena := p.user(t, domain.User{Email: "lena@example.com", PasswordHash: "x", DisplayName: "Mum"})
			if _, err := p.signIn(t); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if tt.want != nil {
				return
			}
			p.Claims["email"] = "new@example.com"
			result := p.mustSignIn(t)
			stored, err := p.users.GetByID(ctx, lena.ID)
			if err != nil || result.User.ID != lena.ID || stored.Email != "lena@example.com" || stored.DisplayName != "Mum" || stored.PasswordHash != "x" {
				t.Fatalf("the account changed: %+v, %v", stored, err)
			}
			// Somebody else gets the address at the provider.
			p.Claims["sub"], p.Claims["email"] = "stranger", "lena@example.com"
			if _, err := p.signIn(t); !errors.Is(err, ErrOIDCLinkDenied) {
				t.Fatalf("a second person came into the account: %v", err)
			}
		})
	}
}

func TestTheListOfDomainsAlsoKeepsKnownPeopleOut(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, domain.SignInProvider{Newcomers: domain.NewcomersEverybody, LinkByEmail: true})
	made := p.mustSignIn(t).User
	p.settings.Newcomers, p.settings.EmailDomains = domain.NewcomersDomains, domain.JSONStringSlice{"example.org"}
	p.save(t)
	if _, err := p.signIn(t); !errors.Is(err, ErrOIDCEmailBlocked) {
		t.Fatalf("an account that the provider made: %v", err)
	}
	p.Claims["email"] = ""
	if _, err := p.signIn(t); !errors.Is(err, ErrOIDCEmailBlocked) {
		t.Fatalf("without an address: %v", err)
	}

	max := p.user(t, domain.User{Email: "max@example.com", PasswordHash: "x"})
	p.Claims["sub"], p.Claims["email"] = "max", "max@example.com"
	if _, err := p.signIn(t); !errors.Is(err, ErrOIDCEmailBlocked) {
		t.Fatalf("an account with the same address: %v", err)
	}
	if err := p.service.signInProviders.Connect(ctx, &domain.UserIdentity{UserID: max.ID, ProviderID: p.settings.ID, Subject: "max"}); err != nil {
		t.Fatal(err)
	}
	if got := p.mustSignIn(t).User.ID; got != max.ID || got == made.ID {
		t.Fatalf("the owner connected account %d, but got %d", max.ID, got)
	}
}

func TestAccountsFromAProviderFollowIt(t *testing.T) {
	p := setUpProvider(t, everybody())
	id := p.mustSignIn(t).User.ID
	p.user(t, domain.User{Email: "taken@example.com"})
	for _, step := range []struct{ email, want string }{{"new@example.com", "new@example.com"}, {"taken@example.com", "new@example.com"}, {"", "new@example.com"}} {
		p.Claims["email"], p.Claims["name"] = step.email, "Lena M."
		p.mustSignIn(t)
		stored, err := p.users.GetByID(context.Background(), id)
		if err != nil || stored.Email != step.want || stored.DisplayName != "Lena M." {
			t.Fatalf("after %q: %+v, %v", step.email, stored, err)
		}
	}
}

func TestSingleSignOnAndAdminRights(t *testing.T) {
	ctx := context.Background()
	admins := domain.JSONStringSlice{"admins"}
	cases := map[string]struct {
		values     domain.JSONStringSlice
		role       string
		groups     []string
		otherAdmin bool
		want       string
	}{
		"no mapping keeps an admin":                {role: domain.RoleAdmin, otherAdmin: true, want: domain.RoleAdmin},
		"mapping takes the rights away":            {values: admins, role: domain.RoleAdmin, otherAdmin: true, want: domain.RoleViewer},
		"mapping keeps the last admin":             {values: admins, role: domain.RoleAdmin, want: domain.RoleAdmin},
		"mapping gives rights":                     {values: admins, role: domain.RoleViewer, groups: []string{"admins"}, want: domain.RoleAdmin},
		"no mapping never gives rights":            {role: domain.RoleViewer, groups: []string{"", "admins"}, want: domain.RoleViewer},
		"mapping keeps an admin who still matches": {values: admins, role: domain.RoleAdmin, groups: []string{"admins"}, want: domain.RoleAdmin},
	}
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			p := setUpProvider(t, domain.SignInProvider{LinkByEmail: true, GroupsClaim: "groups", AdminValues: tt.values})
			p.Claims["groups"] = tt.groups
			lena := p.user(t, domain.User{Email: "lena@example.com", PasswordHash: "x", Role: tt.role})
			if tt.otherAdmin {
				p.user(t, domain.User{Email: "root@example.com", Role: domain.RoleAdmin})
			}
			// The first sign-in connects the account by email, the second one finds it by its subject.
			for _, step := range []string{"first", "second"} {
				p.mustSignIn(t)
				stored, err := p.users.GetByID(ctx, lena.ID)
				if err != nil || stored.Role != tt.want {
					t.Fatalf("%s sign-in: %+v, %v", step, stored, err)
				}
			}
		})
	}
}

func TestGroupsFromAProviderLeaveOthersAlone(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, domain.SignInProvider{LinkByEmail: true, GroupsClaim: "groups"})
	family, friends, byHand := p.group(t, "Family"), p.group(t, "Friends"), p.group(t, "By hand")
	p.settings.GroupMappings = domain.GroupMappingList{
		{GroupID: family, Values: domain.JSONStringSlice{"fam", "family"}}, {GroupID: friends, Values: domain.JSONStringSlice{"friends"}},
		{GroupID: byHand, Values: domain.JSONStringSlice{"family"}}, {GroupID: 999, Values: domain.JSONStringSlice{"family"}},
	}
	p.save(t)
	lena := p.user(t, domain.User{Email: "lena@example.com"})
	if err := p.service.groups.AddMember(ctx, byHand, lena.ID); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		claim any
		want  []uint
	}{
		{[]string{"family", "friends"}, []uint{family, friends, byHand}},
		{[]string{"friends"}, []uint{friends, byHand}},
		{nil, []uint{byHand}},
	} {
		p.Claims["groups"] = step.claim
		p.mustSignIn(t)
		got, err := p.service.groups.ListGroupIDsForUser(ctx, lena.ID)
		if err != nil || !reflect.DeepEqual(sorted(got), step.want) {
			t.Fatalf("claim %v: groups %v, want %v, %v", step.claim, got, step.want, err)
		}
	}
	if !strings.Contains(p.Scopes, "groups") {
		t.Fatalf("the groups were not asked for: %s", p.Scopes)
	}
}

func TestSecondFactorRemembersTheProvider(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, everybody())
	id := p.mustSignIn(t).User.ID
	setup, err := p.service.BeginTOTPSetup(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.service.EnableTOTP(ctx, id, generateTOTP(setup.Secret, testNow())); err != nil {
		t.Fatal(err)
	}
	result := p.mustSignIn(t)
	if !result.MFARequired {
		t.Fatal("the second factor was skipped")
	}
	result, err = p.service.CompleteMFA(ctx, result.MFAToken, setup.RecoveryCodes[0], RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	config := domain.JSONObject{"provider_ids": []any{float64(p.settings.ID)}}
	accepted := func(session *domain.Session, config domain.JSONObject) bool {
		terms := access.Given(domain.Service{}, domain.AccessPolicy{}, domain.AccessMethodOIDCOnly, config)
		return terms.Decide(access.Proofs{Account: func() (access.Person, bool) {
			return access.Person{User: result.User, Providers: access.ProvidersOf(session)}, true
		}}).Allowed()
	}
	if !accepted(result.Session, config) {
		t.Fatal("a session with a second factor does not count as single sign-on")
	}
	if accepted(result.Session, domain.JSONObject{"provider_ids": []any{float64(p.settings.ID + 1)}}) {
		t.Fatal("a service that wants another provider let the session in")
	}
	if accepted(&domain.Session{}, nil) {
		t.Fatal("a session that began with a password counts as single sign-on")
	}
	if accepted(nil, nil) {
		t.Fatal("an API token counts as single sign-on")
	}
}
