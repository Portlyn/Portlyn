package proxy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
	"portlyn/internal/store"
	"portlyn/internal/store/storetest"
)

// gate is a proxy with real accounts. Access tokens are expired as soon as they
// are issued, so whatever lasts longer does not depend on them.
type gate struct {
	manager *Manager
	auth    *auth.Service
	db      *gorm.DB
	users   *store.UserStore
}

func newGate(t *testing.T, options ManagerOptions, routes ...routing.RouteConfig) *gate {
	t.Helper()
	path := filepath.Join(t.TempDir(), "portlyn.db")
	storetest.Migrated(t, path)
	db, err := store.NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("x", 32)
	users := store.NewUserStore(db)
	service, err := auth.NewService(users, store.NewGroupStore(db), store.NewLoginTokenStore(db), store.NewSessionStore(db), store.NewAppSettingsStore(db),
		secret, secret+"b", secret+"o", secret+"m", "portlyn", "https://portlyn.example.com", time.Nanosecond, 30*24*time.Hour, config.OIDCConfig{}, config.OTPConfig{}, time.Hour, config.RateLimitConfig{LoginAttempts: 100, Window: time.Minute}, time.Minute, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.SetVisitStore(store.NewVisitStore(db))
	options.LocalCacheTTL, options.LocalCacheCapacity = time.Hour, 16
	manager := NewManager(newFakeRoutingStore(routes...), NewInMemoryConfigCache(), NewInMemoryConfigBus(), service, nil, nil, nil, options)
	return &gate{manager: manager, auth: service, db: db, users: users}
}

func (g *gate) serve(method, address string, header http.Header, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, address, nil)
	req.RemoteAddr = "203.0.113.5:12345"
	for name, values := range header {
		req.Header[name] = values
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	g.manager.Handler().ServeHTTP(rec, req)
	return rec
}

// signIn returns the login and the answer that hands it over to the host.
func (g *gate) signIn(t *testing.T, email, host, returnTo string) (*auth.LoginResult, *httptest.ResponseRecorder) {
	t.Helper()
	ctx := context.Background()
	user, err := g.users.GetByEmail(ctx, email)
	if err != nil {
		user = &domain.User{Email: email, Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
		if err := g.users.Create(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	login, err := g.auth.CompletePasskeyLogin(ctx, user.ID, auth.RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	token, err := g.auth.IssueSessionBridgeToken(login.User, login.Session, host)
	if err != nil {
		t.Fatal(err)
	}
	query := url.Values{"token": {token}, "returnTo": {returnTo}}
	return login, g.serve(http.MethodGet, "https://"+host+"/_portlyn/session-bridge?"+query.Encode(), nil)
}

func hostCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == auth.SessionCookieName && cookie.MaxAge > 0 {
			return cookie
		}
	}
	t.Fatalf("no session cookie, status %d", rec.Code)
	return nil
}

// echo answers with the credentials that reach the app.
func echo(t *testing.T) string {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", r.Method)
		_, _ = io.WriteString(w, r.Method+" "+strings.Join(r.Header.Values("Authorization"), ",")+" "+r.Header.Get("Cookie"))
	}))
	t.Cleanup(upstream.Close)
	return upstream.URL
}

func protectedRoute(target string) routing.RouteConfig {
	return routing.RouteConfig{
		ID: "3", ServiceID: 3, ServiceName: "Wiki", Host: "wiki.other.test", Path: "/", TargetURL: target,
		Service:         domain.Service{ID: 3, Name: "Wiki", Path: "/"},
		EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModeAuthenticated},
	}
}

var asBrowser = http.Header{"Accept": {"text/html,application/xhtml+xml"}}

func TestSignInLeadsBackToTheRequestedPage(t *testing.T) {
	route := protectedRoute(echo(t))
	route.Path = "/docs"
	gate := newGate(t, ManagerOptions{}, route)

	page := "https://wiki.other.test/docs/a%2Fb?tab=2&q=x"
	rec := gate.serve(http.MethodGet, page, asBrowser)
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil || rec.Code != http.StatusFound || location.Host != "portlyn.example.com" || location.Query().Get("returnTo") != page {
		t.Fatalf("a service on another domain loses its page: %d to %q", rec.Code, rec.Header().Get("Location"))
	}

	_, handover := gate.signIn(t, "lena@example.com", "wiki.other.test", page)
	if got := handover.Header().Get("Location"); handover.Code != http.StatusFound || got != "/docs/a%2Fb?tab=2&q=x" {
		t.Fatalf("landed on %q", got)
	}
	if _, foreign := gate.signIn(t, "lena@example.com", "wiki.other.test", "https://attacker.example/"); foreign.Header().Get("Location") != "/" {
		t.Fatalf("open redirect to %q", foreign.Header().Get("Location"))
	}
}

func TestHostCookieLastsAsLongAsTheSession(t *testing.T) {
	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	login, handover := gate.signIn(t, "lena@example.com", "wiki.other.test", "/")
	cookie := hostCookie(t, handover)
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" || cookie.Path != "/" {
		t.Fatalf("unsafe cookie: %+v", cookie)
	}
	if time.Duration(cookie.MaxAge)*time.Second < 30*24*time.Hour {
		t.Fatalf("the cookie ends before the session, after %d s", cookie.MaxAge)
	}
	if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", asBrowser, cookie); rec.Code != http.StatusOK {
		t.Fatalf("signed out although the session is active: %d", rec.Code)
	}

	// Somebody who only uses services never opens the dashboard to renew.
	long := time.Now().UTC().Add(-time.Hour)
	if err := gate.db.Model(&domain.Session{}).Where("id = ?", login.Session.ID).Updates(map[string]any{"last_seen_at": long, "expires_at": time.Now().UTC().Add(time.Minute)}).Error; err != nil {
		t.Fatal(err)
	}
	gate.serve(http.MethodGet, "https://wiki.other.test/", asBrowser, cookie)
	var session domain.Session
	if err := gate.db.First(&session, login.Session.ID).Error; err != nil {
		t.Fatal(err)
	}
	if time.Until(session.ExpiresAt) < 29*24*time.Hour || time.Since(*session.LastSeenAt) > time.Minute {
		t.Fatalf("using a service did not renew the session: until %s, seen %s", session.ExpiresAt, session.LastSeenAt)
	}

	if err := gate.db.Model(&domain.Session{}).Where("id = ?", login.Session.ID).Update("expires_at", time.Now().UTC().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", asBrowser, cookie); rec.Code != http.StatusFound {
		t.Fatalf("an expired session still opens the service: %d", rec.Code)
	}
}

func TestHandoverAddressIsWorthlessOnceUsed(t *testing.T) {
	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	login, _ := gate.signIn(t, "lena@example.com", "wiki.other.test", "")
	token, err := gate.auth.IssueSessionBridgeToken(login.User, login.Session, "wiki.other.test")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	claims := map[string]any{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	claims["itself"] = token
	for name, value := range claims {
		text, ok := value.(string)
		if !ok {
			continue
		}
		cookie := &http.Cookie{Name: auth.SessionCookieName, Value: text}
		if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", nil, cookie); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%s from the address opens the service, status %d", name, rec.Code)
		}
	}
}

func TestHostAccessEndsAtOnce(t *testing.T) {
	ctx := context.Background()
	ends := map[string]func(t *testing.T, gate *gate, login *auth.LoginResult){
		"revoked": func(t *testing.T, gate *gate, login *auth.LoginResult) {
			if err := gate.auth.RevokeSession(ctx, login.User.ID, login.Session.ID); err != nil {
				t.Fatal(err)
			}
		},
		"signed out with an expired access token": func(t *testing.T, gate *gate, login *auth.LoginResult) {
			if err := gate.auth.Logout(ctx, "", login.RefreshToken); err != nil {
				t.Fatal(err)
			}
		},
		"turned off": func(t *testing.T, gate *gate, login *auth.LoginResult) {
			if err := gate.users.UpdateColumns(ctx, login.User.ID, map[string]any{"active": false}); err != nil {
				t.Fatal(err)
			}
			gate.auth.InvalidateUser(login.User.ID)
		},
		"left the group": func(t *testing.T, gate *gate, login *auth.LoginResult) {
			if err := gate.db.Where("user_id = ?", login.User.ID).Delete(&domain.GroupMembership{}).Error; err != nil {
				t.Fatal(err)
			}
			gate.auth.InvalidateUser(login.User.ID)
		},
	}
	for name, end := range ends {
		t.Run(name, func(t *testing.T) {
			route := protectedRoute(echo(t))
			route.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedGroups: domain.JSONUintSlice{1}}
			gate := newGate(t, ManagerOptions{}, route)
			login, handover := gate.signIn(t, "lena@example.com", "wiki.other.test", "/")
			if err := gate.db.Create(&domain.Group{ID: 1, Name: "Family"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := gate.db.Create(&domain.GroupMembership{GroupID: 1, UserID: login.User.ID}).Error; err != nil {
				t.Fatal(err)
			}
			cookie := hostCookie(t, handover)
			if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", nil, cookie); rec.Code != http.StatusOK {
				t.Fatalf("no access before: %d", rec.Code)
			}
			end(t, gate, login)
			if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", nil, cookie); rec.Code == http.StatusOK {
				t.Fatal("still has access")
			}
		})
	}
}

func TestAuthorizationHeaderOfTheAppPassesTheLogin(t *testing.T) {
	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	login, handover := gate.signIn(t, "lena@example.com", "wiki.other.test", "/")
	cookie := hostCookie(t, handover)
	app := &http.Cookie{Name: "app", Value: "1"}

	for header, reaches := range map[string]string{
		"Bearer app-token":                              "Bearer app-token",
		"Basic YXBwOnB3":                                "Basic YXBwOnB3",
		"Bearer ey.not.ours":                            "Bearer ey.not.ours",
		"Bearer " + login.Token:                         "",
		"bearer   " + cookie.Value:                      "",
		"Bearer plyn_00_unknown":                        "",
		"Bearer " + login.Token + ", Basic YXBwOnB3":    "",
		`Token token="` + login.Token + `", app="wiki"`: "",
		`Digest username="lena", realm="wiki"`:          `Digest username="lena", realm="wiki"`,
	} {
		rec := gate.serve(http.MethodGet, "https://wiki.other.test/api", http.Header{"Authorization": {header}}, cookie, app)
		if rec.Code != http.StatusOK || rec.Body.String() != "GET "+reaches+" app=1" {
			t.Errorf("%q: %d %q", header, rec.Code, rec.Body.String())
		}
	}
	rec := gate.serve(http.MethodGet, "https://wiki.other.test/api", http.Header{"Authorization": {"Bearer app-token", "Bearer " + login.Token}}, cookie)
	if rec.Code != http.StatusOK || rec.Body.String() != "GET Bearer app-token " {
		t.Errorf("a second header leaks: %d %q", rec.Code, rec.Body.String())
	}
	if rec := gate.serve(http.MethodGet, "https://wiki.other.test/api", http.Header{"Authorization": {"Bearer app-token"}}); rec.Code != http.StatusUnauthorized {
		t.Errorf("a foreign token alone opens the service: %d", rec.Code)
	}
}

func TestOnlyPagesAreSentToTheSignInPage(t *testing.T) {
	pinHash, err := cheapHash("4711")
	if err != nil {
		t.Fatal(err)
	}
	for method, settings := range map[string]domain.JSONObject{
		domain.AccessMethodSession:   {},
		domain.AccessMethodOIDCOnly:  {},
		domain.AccessMethodPIN:       {"pin_hash": pinHash},
		domain.AccessMethodEmailCode: {},
	} {
		route := protectedRoute(echo(t))
		route.EffectiveMethod, route.EffectiveMethodConfig = method, settings
		gate := newGate(t, ManagerOptions{}, route)
		for accept, want := range map[string]int{"text/html": http.StatusFound, "*/*": http.StatusUnauthorized, "application/json": http.StatusUnauthorized, "": http.StatusUnauthorized} {
			rec := gate.serve(http.MethodGet, "https://wiki.other.test/api", http.Header{"Accept": {accept}})
			if rec.Code != want {
				t.Errorf("%s, Accept %q: got %d", method, accept, rec.Code)
			}
			if want == http.StatusUnauthorized && (rec.Header().Get("Content-Type") != "application/json" || !strings.Contains(rec.Body.String(), `"unauthorized"`)) {
				t.Errorf("%s: not an answer for an app: %q", method, rec.Body.String())
			}
		}
		// Browsers repeat the credentials of the app on every page.
		if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", http.Header{"Accept": {"text/html"}, "Authorization": {"Basic YXBwOnB3"}}); rec.Code != http.StatusFound {
			t.Errorf("%s: a page with app credentials got %d", method, rec.Code)
		}
	}
}

func TestPreflightReachesTheAppAfterTheOtherChecks(t *testing.T) {
	preflight := func(extra http.Header) http.Header {
		header := http.Header{"Origin": {"https://app.example.com"}, "Access-Control-Request-Method": {"PUT"}}
		for name, values := range extra {
			header[name] = values
		}
		return header
	}
	closed := time.Now().UTC().Add(-3 * time.Hour)
	cases := map[string]struct {
		change func(*routing.RouteConfig)
		method string
		header http.Header
		want   int
	}{
		"account":         {header: preflight(nil), want: http.StatusOK},
		"group":           {header: preflight(nil), want: http.StatusOK, change: func(r *routing.RouteConfig) { r.EffectivePolicy.AccessMode = domain.AccessModeRestricted }},
		"pin":             {header: preflight(nil), want: http.StatusOK, change: func(r *routing.RouteConfig) { r.EffectiveMethod = domain.AccessMethodPIN }},
		"blocked address": {header: preflight(nil), want: http.StatusForbidden, change: func(r *routing.RouteConfig) { r.BlockCIDRs = []string{"203.0.113.0/24"} }},
		"refusing rule": {header: preflight(nil), want: http.StatusForbidden, change: func(r *routing.RouteConfig) {
			r.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Paths: []string{"/api"}}}
		}},
		"country unknown": {header: preflight(nil), want: http.StatusServiceUnavailable, change: func(r *routing.RouteConfig) { r.AllowedCountries = []string{"DE"} }},
		"closed": {header: preflight(nil), want: http.StatusForbidden, change: func(r *routing.RouteConfig) {
			r.AccessWindows = []domain.AccessWindow{{StartTime: closed.Format("15:04"), EndTime: closed.Add(time.Hour).Format("15:04")}}
		}},
		"no origin":       {header: http.Header{"Access-Control-Request-Method": {"PUT"}}, want: http.StatusUnauthorized},
		"no method":       {header: http.Header{"Origin": {"https://app.example.com"}}, want: http.StatusUnauthorized},
		"other method":    {method: http.MethodDelete, header: preflight(nil), want: http.StatusUnauthorized},
		"method override": {header: preflight(http.Header{"X-Http-Method-Override": {"DELETE"}}), want: http.StatusUnauthorized},
		"hidden override": {header: preflight(http.Header{"X_http_method_override": {"DELETE"}}), want: http.StatusUnauthorized},
		"upgrade":         {header: preflight(http.Header{"Upgrade": {"websocket"}}), want: http.StatusUnauthorized},
		"credentials":     {header: preflight(http.Header{"Authorization": {"Bearer x"}}), want: http.StatusUnauthorized},
	}
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			route := protectedRoute(echo(t))
			if tt.change != nil {
				tt.change(&route)
			}
			if tt.method == "" {
				tt.method = http.MethodOptions
			}
			rec := newGate(t, ManagerOptions{}, route).serve(tt.method, "https://wiki.other.test/api", tt.header)
			if rec.Code != tt.want {
				t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
			}
			if tt.want == http.StatusOK && rec.Header().Get("Allow") != "OPTIONS" {
				t.Fatalf("the app was not asked: %v", rec.Header())
			}
		})
	}

	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	req := httptest.NewRequest(http.MethodOptions, "https://wiki.other.test/api", strings.NewReader("{}"))
	req.RemoteAddr, req.Header = "203.0.113.5:1", preflight(nil)
	rec := httptest.NewRecorder()
	gate.manager.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("a preflight with a body got %d", rec.Code)
	}
}

func TestChangedPINEndsAccess(t *testing.T) {
	hash := func(pin string) string {
		value, err := cheapHash(pin)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	current := hash("4711")
	route := protectedRoute(echo(t))
	route.EffectiveMethod, route.EffectiveMethodConfig = domain.AccessMethodPIN, domain.JSONObject{"pin_hash": current}
	gate := newGate(t, ManagerOptions{}, route)

	enter := func(grant auth.RouteGrant) *http.Cookie {
		token, err := gate.auth.IssueRouteAccessBridgeToken(grant, "wiki.other.test", "https://wiki.other.test/page?a=1")
		if err != nil {
			t.Fatal(err)
		}
		rec := gate.serve(http.MethodGet, "https://wiki.other.test/_portlyn/route-access?token="+token, nil)
		if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/page?a=1" {
			t.Fatalf("handover: %d to %q", rec.Code, rec.Header().Get("Location"))
		}
		return rec.Result().Cookies()[0]
	}
	open := func(cookie *http.Cookie) int {
		return gate.serve(http.MethodGet, "https://wiki.other.test/", nil, cookie).Code
	}

	cookie := enter(auth.RouteGrant{ServiceID: 3, Method: domain.AccessMethodPIN, PINFingerprint: gate.auth.PINFingerprint(current)})
	if code := open(cookie); code != http.StatusOK {
		t.Fatalf("the PIN did not open the service: %d", code)
	}
	if code := open(enter(auth.RouteGrant{ServiceID: 3, Method: domain.AccessMethodPIN})); code != http.StatusUnauthorized {
		t.Fatalf("a cookie from an older version still opens the service: %d", code)
	}

	route.EffectiveMethodConfig = domain.JSONObject{"pin_hash": hash("0815")}
	if err := gate.manager.routes.(*fakeRoutingStore).UpsertRoute(context.Background(), route); err != nil {
		t.Fatal(err)
	}
	if err := gate.manager.InvalidateHost(context.Background(), route.Host); err != nil {
		t.Fatal(err)
	}
	if code := open(cookie); code != http.StatusUnauthorized {
		t.Fatalf("the old PIN still opens the service: %d", code)
	}
}

func TestDashboardHSTSLeavesOtherSubdomainsAlone(t *testing.T) {
	gate := newGate(t, ManagerOptions{AdminHost: "portlyn.example.com", EmbeddedAdminUI: http.NotFoundHandler()})
	rec := gate.serve(http.MethodGet, "https://portlyn.example.com/", nil)
	if got := rec.Header().Get("Strict-Transport-Security"); got != "max-age=63072000" {
		t.Fatalf("got %q", got)
	}
}

func TestVisitorsCannotPickTheirAddress(t *testing.T) {
	route := protectedRoute(echo(t))
	route.EffectivePolicy.AccessMode = domain.AccessModePublic
	route.AllowCIDRs = []string{"192.168.0.0/16"}
	gate := newGate(t, ManagerOptions{TrustedProxyCIDRs: []string{"203.0.113.5/32"}}, route)
	for name, tt := range map[string]struct {
		chain []string
		want  int
	}{
		"at home":                       {[]string{"192.168.1.7"}, http.StatusOK},
		"elsewhere":                     {[]string{"198.51.100.7"}, http.StatusForbidden},
		"faked in front of the address": {[]string{"192.168.1.7, 198.51.100.7"}, http.StatusForbidden},
		"faked in a line of its own":    {[]string{"192.168.1.7", "198.51.100.7"}, http.StatusForbidden},
	} {
		if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", http.Header{"X-Forwarded-For": tt.chain}); rec.Code != tt.want {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}
}
