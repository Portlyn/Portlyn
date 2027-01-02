package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
)

func addUser(t *testing.T, server *Server, email, role string) (*domain.User, *auth.LoginResult) {
	t.Helper()
	ctx := context.Background()
	user := &domain.User{Email: email, Role: role, Active: true, AuthProvider: domain.AuthProviderLocal}
	if err := server.users.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	login, err := server.auth.CompletePasskeyLogin(ctx, user.ID, auth.RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	return user, login
}

func callAPI(t *testing.T, server *Server, method, path, body, token string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	} else {
		csrf := mustIssueCSRFToken(t, server)
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	return rec
}

func addService(t *testing.T, server *Server, item domain.Service) domain.Service {
	t.Helper()
	ctx := context.Background()
	zone, err := server.domains.GetByName(ctx, "example.com")
	if err != nil {
		zone = &domain.Domain{Name: "example.com", Type: "manual", Notes: "at home", IPAllowlist: domain.JSONStringSlice{"203.0.113.0/24"}}
		if err := server.domains.Create(ctx, zone); err != nil {
			t.Fatal(err)
		}
	}
	item.DomainID, item.Subdomain, item.TLSMode, item.TargetURL = zone.ID, strings.ToLower(item.Name), "auto", "http://127.0.0.1:9"
	if item.Path == "" {
		item.Path = "/"
	}
	if err := server.services.Create(ctx, &item); err != nil {
		t.Fatal(err)
	}
	return item
}

func TestRenewalOverTheAPI(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	user, login := addUser(t, server, "lena@example.com", domain.RoleViewer)
	refresh := &http.Cookie{Name: auth.RefreshCookieName, Value: login.RefreshToken}

	rec := callAPI(t, server, http.MethodPost, "/api/v1/auth/refresh", "", "", refresh)
	if rec.Code != http.StatusOK {
		t.Fatalf("renewal: %d %s", rec.Code, rec.Body.String())
	}
	var session, renewed *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		switch cookie.Name {
		case auth.SessionCookieName:
			session = cookie
		case auth.RefreshCookieName:
			renewed = cookie
		}
	}
	if session == nil || renewed == nil || !renewed.HttpOnly || renewed.SameSite != http.SameSiteStrictMode || renewed.MaxAge != int(server.cfg.RefreshTokenTTL.Seconds()) {
		t.Fatalf("cookies: %+v %+v", session, renewed)
	}

	if err := server.users.UpdateColumns(context.Background(), user.ID, map[string]any{"active": false}); err != nil {
		t.Fatal(err)
	}
	if rec := callAPI(t, server, http.MethodPost, "/api/v1/auth/refresh", "", "", renewed); rec.Code != http.StatusUnauthorized {
		t.Fatalf("an account that is turned off: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSigningOutWithoutAnAccessTokenEndsTheSession(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	_, login := addUser(t, server, "lena@example.com", domain.RoleViewer)
	if rec := callAPI(t, server, http.MethodPost, "/api/v1/auth/logout", "", "", &http.Cookie{Name: auth.RefreshCookieName, Value: login.RefreshToken}); rec.Code != http.StatusOK {
		t.Fatalf("sign out: %d", rec.Code)
	}
	session, err := server.sessions.GetByID(context.Background(), login.Session.ID)
	if err != nil || session.RevokedAt == nil {
		t.Fatalf("the session is still active: %v", err)
	}
}

func TestAdminChangesEndSessions(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	admin, adminLogin := addUser(t, server, "admin@example.com", domain.RoleAdmin)
	for name, body := range map[string]string{"lena": `{"active":false}`, "tom": `{"password":"AnotherPass123!"}`} {
		user, login := addUser(t, server, name+"@example.com", domain.RoleViewer)
		if rec := callAPI(t, server, http.MethodPatch, "/api/v1/users/"+fmt.Sprint(user.ID), body, adminLogin.Token); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
		if session, err := server.sessions.GetByID(ctx, login.Session.ID); err != nil || session.RevokedAt == nil {
			t.Errorf("%s: %s left the session active", name, body)
		}
	}
	if rec := callAPI(t, server, http.MethodPatch, "/api/v1/users/"+fmt.Sprint(admin.ID), `{"password":"AnotherPass123!"}`, adminLogin.Token); rec.Code != http.StatusOK {
		t.Fatalf("own password: %d %s", rec.Code, rec.Body.String())
	}
	if session, err := server.sessions.GetByID(ctx, adminLogin.Session.ID); err != nil || session.RevokedAt != nil {
		t.Error("changing the own password signed the admin out")
	}
}

func TestCodeRequestsDoNotRevealAccounts(t *testing.T) {
	// The mail server accepts connections and never answers.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) { cfg.OTP.ResponseIncludesCode = false })
	defer cleanup()
	ctx := context.Background()
	addUser(t, server, "lena@example.com", domain.RoleViewer)
	off, _ := addUser(t, server, "off@example.com", domain.RoleViewer)
	if err := server.users.UpdateColumns(ctx, off.ID, map[string]any{"active": false}); err != nil {
		t.Fatal(err)
	}
	request := func(email string) (int, []string) {
		started := time.Now()
		rec := callAPI(t, server, http.MethodPost, "/api/v1/auth/request-otp", `{"email":"`+email+`"}`, "")
		if took := time.Since(started); took > 2*time.Second {
			t.Errorf("%s: the answer waits for the mail server, %s", email, took)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		keys := make([]string, 0, len(body))
		for key := range body {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		return rec.Code, keys
	}

	offered := func() bool {
		return strings.Contains(callAPI(t, server, http.MethodGet, "/api/v1/auth/config", "", "").Body.String(), `"otp_enabled":true`)
	}
	if offered() {
		t.Error("codes are offered without a mail server")
	}

	addresses := []string{"lena@example.com", "off@example.com", "nobody@example.com"}
	for _, email := range addresses {
		if code, _ := request(email); code != http.StatusConflict {
			t.Errorf("%s without a mail server: %d", email, code)
		}
	}

	settings, err := server.appSettings.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.SMTPEnabled, settings.SMTPHost, settings.SMTPPort, settings.SMTPFromEmail = true, "127.0.0.1", listener.Addr().(*net.TCPAddr).Port, "hub@example.com"
	if err := server.appSettings.Upsert(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if !offered() {
		t.Error("codes are not offered although there is a mail server")
	}
	// More often than the limit allows, so the limited answer is covered too.
	for range 12 {
		for _, email := range addresses {
			if code, keys := request(email); code != http.StatusOK || !reflect.DeepEqual(keys, []string{"expires_at"}) {
				t.Fatalf("%s: %d %v", email, code, keys)
			}
		}
	}
}

func TestAskToSignInWorksOnAPublicService(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	_, login := addUser(t, server, "lena@example.com", domain.RoleViewer)
	addService(t, server, domain.Service{Name: "Site", AccessMode: domain.AccessModePublic, Enabled: true, AccessRules: domain.AccessRuleList{{Action: domain.AccessRuleAuthenticate, Paths: []string{"/admin"}}}})
	addService(t, server, domain.Service{Name: "Blog", AccessMode: domain.AccessModePublic, Enabled: true, AccessRules: domain.AccessRuleList{{Action: domain.AccessRuleDeny, Paths: []string{"/admin"}}}})

	if rec := requestSessionBridge(t, server, login.Token, "site.example.com"); rec.Code != http.StatusOK {
		t.Fatalf("no way in: %d %s", rec.Code, rec.Body.String())
	}
	if rec := requestSessionBridge(t, server, login.Token, "blog.example.com"); rec.Code != http.StatusForbidden {
		t.Fatalf("a public service without such a rule needs no session: %d", rec.Code)
	}
}

func TestAppsOfAViewer(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	_, login := addUser(t, server, "lena@example.com", domain.RoleViewer)
	addService(t, server, domain.Service{Name: "Photos", AccessMode: domain.AccessModePublic, Enabled: true})
	addService(t, server, domain.Service{Name: "Wiki", AccessMode: domain.AccessModeAuthenticated, Enabled: true})
	addService(t, server, domain.Service{Name: "Nobody", AccessMode: domain.AccessModeRestricted, Enabled: true})
	paused := addService(t, server, domain.Service{Name: "Paused", AccessMode: domain.AccessModePublic})
	if err := server.db.Model(&domain.Service{}).Where("id = ?", paused.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}

	rec := callAPI(t, server, http.MethodGet, "/api/v1/services", "", login.Token)
	var apps []struct {
		Name      string         `json:"name"`
		Hostname  string         `json:"hostname"`
		Subdomain string         `json:"subdomain"`
		Domain    map[string]any `json:"domain"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &apps); err != nil {
		t.Fatal(err)
	}
	hosts := make([]string, 0, len(apps))
	for _, app := range apps {
		hosts = append(hosts, app.Hostname)
		if app.Subdomain == "" || app.Domain["notes"] != "" || len(app.Domain["ip_allowlist"].([]any)) != 0 {
			t.Errorf("%s: %+v", app.Name, app)
		}
	}
	slices.Sort(hosts)
	if !reflect.DeepEqual(hosts, []string{"photos.example.com", "wiki.example.com"}) {
		t.Fatalf("got %v", hosts)
	}
}

func TestPINHandoverKeepsThePort(t *testing.T) {
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) { cfg.FrontendBaseURL = "http://localhost:8443" })
	defer cleanup()
	pin, err := cheapHash("4711")
	if err != nil {
		t.Fatal(err)
	}
	service := addService(t, server, domain.Service{Name: "Wiki", AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN, AccessMethodConfig: domain.JSONObject{"pin_hash": pin}, Enabled: true})
	for returnTo, host := range map[string]string{
		"http://wiki.example.com:8443/page": "wiki.example.com:8443",
		"http://wiki.example.com:9999/page": "wiki.example.com",
		"http://wiki.example.com/page":      "wiki.example.com",
	} {
		rec := callAPI(t, server, http.MethodPost, "/api/v1/route-auth/pin?returnTo="+url.QueryEscape(returnTo), `{"service_id":`+fmt.Sprint(service.ID)+`,"pin":"4711"}`, "")
		var body struct {
			BridgeURL string `json:"bridge_url"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		target, err := url.Parse(body.BridgeURL)
		if err != nil || target.Host != host {
			t.Errorf("%s: %d, handed over to %q", returnTo, rec.Code, body.BridgeURL)
			continue
		}
		claims, err := server.auth.ParseRouteAccessBridgeToken(target.Query().Get("token"))
		if err != nil || claims.PINFingerprint != server.auth.PINFingerprint(pin) || claims.ServiceID != service.ID {
			t.Errorf("claims %+v: %v", claims, err)
		}
	}
}

func TestHandoversAndLinksUseTheSchemeOfTheHub(t *testing.T) {
	for _, test := range []struct {
		dashboard, proto, scheme string
	}{
		{"http://192.168.1.5:8000", "http", "http"},
		{"http://portlyn.example.com", "https", "https"},
		{"https://portlyn.example.com", "https", "https"},
		{"https://portlyn.example.com", "http", "https"},
		{"https://portlyn.example.com", "", "https"},
	} {
		server, cleanup := newIntegrationServer(t, func(cfg *config.Config) {
			cfg.FrontendBaseURL, cfg.AllowInsecureDevMode = test.dashboard, false
			cfg.TrustedProxyCIDRs = []string{"192.0.2.0/24"}
		})
		service := addService(t, server, domain.Service{Name: "Wiki", AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN, Enabled: true})
		request := httptest.NewRequest(http.MethodPost, "/api/v1/route-auth/pin?returnTo="+url.QueryEscape("http://wiki.example.com/page"), nil)
		if test.proto != "" {
			request.Header.Set("X-Forwarded-Proto", test.proto)
		}
		stored, err := server.services.GetByID(t.Context(), service.ID)
		if err != nil {
			t.Fatal(err)
		}
		address, err := server.buildRouteAccessBridgeURL(request, stored, auth.RouteGrant{Method: domain.AccessMethodPIN})
		if err != nil || !strings.HasPrefix(address, test.scheme+"://wiki.example.com/") {
			t.Errorf("%+v: %q %v", test, address, err)
		}
		if link := server.sharedLinkURL(request, stored, "secret"); !strings.HasPrefix(link, test.scheme+"://wiki.example.com") {
			t.Errorf("%+v: %q", test, link)
		}
		cleanup()
	}
}

func TestAPIHSTSLeavesOtherSubdomainsAlone(t *testing.T) {
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) { cfg.AllowInsecureDevMode = false })
	defer cleanup()
	if got := callAPI(t, server, http.MethodGet, "/livez", "", "").Header().Get("Strict-Transport-Security"); got != "max-age=63072000" {
		t.Fatalf("got %q", got)
	}
}
