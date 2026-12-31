package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"
	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// provider signs in everybody as lena and puts the claims of the test into the token.
type provider struct {
	service *Service
	users   *store.UserStore
	claims  map[string]any
	nonce   string
	db      *gorm.DB
}

func newProvider(t *testing.T, cfg config.OIDCConfig) *provider {
	t.Helper()
	service, users, db := newServiceWithDatabase(t)
	p := &provider{service: service, users: users, db: db, claims: map[string]any{}}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issuer = "https://id.example.com"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		claims := jwt.MapClaims{"iss": issuer, "sub": "lena", "aud": "portlyn", "exp": time.Now().Add(time.Minute).Unix(), "nonce": p.nonce, "email": "lena@example.com", "email_verified": true}
		for name, value := range p.claims {
			claims[name] = value
		}
		raw, _ := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": raw})
	}))
	t.Cleanup(server.Close)

	cfg.Enabled, cfg.ClientID, cfg.IssuerURL, cfg.AllowEmailLinking, cfg.ManageRoles = true, "portlyn", issuer, true, true
	service.fallbackOIDC = cfg
	current := service.currentOIDCConfig(context.Background())
	cacheKey, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	service.oidcCacheKey = string(cacheKey)
	service.oidcCache = &OIDCAuthenticator{
		cfg:         current,
		oauthConfig: oauth2.Config{ClientID: "portlyn", Endpoint: oauth2.Endpoint{AuthURL: issuer + "/auth", TokenURL: server.URL}},
		verifier:    oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{ClientID: "portlyn"}),
		stateSecret: service.oidcStateSecret,
		httpClient:  server.Client(),
	}
	return p
}

func (p *provider) start(t *testing.T, cookies ...*http.Cookie) (string, *http.Cookie) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/start", nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	raw, err := p.service.StartOIDC(rec, req, "/services", true)
	if err != nil {
		t.Fatal(err)
	}
	target, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	p.nonce = target.Query().Get("nonce")
	return target.Query().Get("state"), rec.Result().Cookies()[0]
}

func (p *provider) finish(state string, cookies ...*http.Cookie) (*LoginResult, error) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/oidc/callback", nil)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	result, _, _, err := p.service.CompleteOIDC(req, "code", state, RequestMetadata{RemoteAddr: "203.0.113.5", UserAgent: "Firefox"}, true)
	return result, err
}

func (p *provider) signIn(t *testing.T) *LoginResult {
	t.Helper()
	state, cookie := p.start(t)
	result, err := p.finish(state, cookie)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSingleSignOnBelongsToTheBrowserThatStartedIt(t *testing.T) {
	p := newProvider(t, config.OIDCConfig{})
	_, victim := p.start(t)
	state, cookie := p.start(t)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Name != "__Host-portlyn_oidc" || cookie.Path != "/" || cookie.Domain != "" {
		t.Fatalf("unsafe cookie: %+v", cookie)
	}
	if _, err := p.finish(state); !errors.Is(err, ErrOIDCStateRejected) {
		t.Fatalf("a browser without the cookie: %v", err)
	}
	if _, err := p.finish(state, victim); !errors.Is(err, ErrOIDCStateRejected) {
		t.Fatalf("a browser with a sign-in of its own: %v", err)
	}
	result, err := p.finish(state, cookie)
	if err != nil {
		t.Fatal(err)
	}
	if result.Session.RemoteAddr != "203.0.113.5" || result.Session.UserAgent != "Firefox" {
		t.Fatalf("session without address or browser: %+v", result.Session)
	}
}

func TestSingleSignOnWorksInTwoTabs(t *testing.T) {
	p := newProvider(t, config.OIDCConfig{})
	first, cookie := p.start(t)
	nonce := p.nonce
	second, renewed := p.start(t, cookie)
	if _, err := p.finish(second, renewed); err != nil {
		t.Fatal(err)
	}
	p.nonce = nonce
	if _, err := p.finish(first, renewed); err != nil {
		t.Fatal(err)
	}
}

func TestSingleSignOnAndAdminRights(t *testing.T) {
	ctx := context.Background()
	mapping := config.OIDCConfig{AdminRoleClaimPath: "groups", AdminRoleValue: "admins"}
	cases := map[string]struct {
		cfg        config.OIDCConfig
		role       string
		groups     []string
		otherAdmin bool
		want       string
	}{
		"no mapping keeps an admin":                {cfg: config.OIDCConfig{AdminRoleClaimPath: "groups"}, role: domain.RoleAdmin, otherAdmin: true, want: domain.RoleAdmin},
		"mapping takes the rights away":            {cfg: mapping, role: domain.RoleAdmin, otherAdmin: true, want: domain.RoleViewer},
		"mapping keeps the last admin":             {cfg: mapping, role: domain.RoleAdmin, want: domain.RoleAdmin},
		"mapping gives rights":                     {cfg: mapping, role: domain.RoleViewer, groups: []string{"admins"}, want: domain.RoleAdmin},
		"no mapping never gives rights":            {cfg: config.OIDCConfig{AdminRoleClaimPath: "groups"}, role: domain.RoleViewer, groups: []string{"", "admins"}, want: domain.RoleViewer},
		"mapping keeps an admin who still matches": {cfg: mapping, role: domain.RoleAdmin, groups: []string{"admins"}, want: domain.RoleAdmin},
	}
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			p := newProvider(t, tt.cfg)
			p.claims["groups"] = tt.groups
			lena := &domain.User{Email: "lena@example.com", PasswordHash: "x", Role: tt.role, Active: true, AuthProvider: domain.AuthProviderLocal}
			if err := p.users.Create(ctx, lena); err != nil {
				t.Fatal(err)
			}
			if tt.otherAdmin {
				if err := p.users.Create(ctx, &domain.User{Email: "root@example.com", Role: domain.RoleAdmin, Active: true, AuthProvider: domain.AuthProviderLocal}); err != nil {
					t.Fatal(err)
				}
			}
			// The first sign-in links the account by email, the second one finds it by its subject.
			for _, step := range []string{"first", "second"} {
				p.signIn(t)
				stored, err := p.users.GetByID(ctx, lena.ID)
				if err != nil {
					t.Fatal(err)
				}
				if stored.Role != tt.want || stored.AuthProvider != domain.AuthProviderOIDC {
					t.Fatalf("%s sign-in: role %s, provider %s", step, stored.Role, stored.AuthProvider)
				}
			}
		})
	}
}

func TestRightsTakenAwayBySingleSignOnEndAtOnce(t *testing.T) {
	ctx := context.Background()
	p := newProvider(t, config.OIDCConfig{AdminRoleClaimPath: "groups", AdminRoleValue: "admins"})
	p.service.cacheTTL = time.Minute
	if err := p.users.Create(ctx, &domain.User{Email: "root@example.com", Role: domain.RoleAdmin, Active: true, AuthProvider: domain.AuthProviderLocal}); err != nil {
		t.Fatal(err)
	}
	p.claims["groups"] = []string{"admins"}
	laptop := p.signIn(t)
	if user, _, _, err := p.service.AuthenticateAccessToken(ctx, laptop.Token); err != nil || user.Role != domain.RoleAdmin {
		t.Fatalf("not an admin before: %v %v", user, err)
	}
	p.claims["groups"] = []string{}
	p.signIn(t)
	if user, _, _, err := p.service.AuthenticateAccessToken(ctx, laptop.Token); err != nil || user.Role != domain.RoleViewer {
		t.Fatalf("the other browser keeps the rights: %v %v", user, err)
	}
}

func TestSingleSignOnTakesNoAddressThatNobodyChecked(t *testing.T) {
	p := newProvider(t, config.OIDCConfig{})
	user := &domain.User{Email: "lena@example.com", PasswordHash: "known to a stranger", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal, EmailSelfChosen: true}
	if err := p.users.Create(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	state, cookie := p.start(t)
	if _, err := p.finish(state, cookie); !errors.Is(err, ErrOIDCLinkDenied) {
		t.Fatalf("the account of a stranger was taken over: %v", err)
	}
	if err := p.users.UpdateColumns(context.Background(), user.ID, map[string]any{"email_self_chosen": false}); err != nil {
		t.Fatal(err)
	}
	if result := p.signIn(t); result.User.ID != user.ID {
		t.Fatal("not linked")
	}
}

func TestSingleSignOnThatTakesTheAdminRoleEndsAdminInvitations(t *testing.T) {
	p := newProvider(t, config.OIDCConfig{AdminRoleValue: "admins", AdminRoleClaimPath: "groups"})
	ctx, db := context.Background(), p.db
	p.claims["groups"] = []string{"admins"}
	lena := p.signIn(t).User
	if err := p.users.Create(ctx, &domain.User{Email: "other@example.com", Role: domain.RoleAdmin, Active: true}); err != nil {
		t.Fatal(err)
	}
	invitations := store.NewInvitationStore(db)
	invitation := &domain.Invitation{Name: "Accomplice", Role: domain.RoleAdmin, TokenHash: "hash", ExpiresAt: time.Now().Add(time.Hour), CreatedByID: &lena.ID}
	if err := invitations.Create(ctx, invitation, time.Now()); err != nil {
		t.Fatal(err)
	}
	p.claims["groups"] = []string{}
	if role := p.signIn(t).User.Role; role != domain.RoleViewer {
		t.Fatal(role)
	}
	if _, err := invitations.GetByID(ctx, invitation.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the invitation still works: %v", err)
	}
}
