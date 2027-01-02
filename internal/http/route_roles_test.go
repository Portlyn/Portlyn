package http

import (
	"context"
	stdhttp "net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

// Who may call a route. Everything that is not listed here is for admins, so a
// new route that anybody else reaches has to be added on purpose.
var (
	openRoutes = []string{
		"GET /livez", "GET /readyz", "GET /healthz", "GET /install.sh", "GET /install.ps1", "GET /metrics",
		"POST /api/v1/auth/login", "POST /api/v1/auth/break-glass/login", "POST /api/v1/auth/rescue",
		"POST /api/v1/auth/request-otp", "POST /api/v1/auth/verify-otp", "POST /api/v1/auth/verify-mfa",
		"POST /api/v1/auth/passkey/begin-login", "POST /api/v1/auth/passkey/finish-login",
		"POST /api/v1/auth/refresh", "POST /api/v1/auth/logout",
		"GET /api/v1/auth/oidc/start", "GET /api/v1/auth/oidc/callback", "GET /api/v1/auth/config",
		"POST /api/v1/auth/invitation/open", "POST /api/v1/auth/invitation/accept",
		"POST /api/v1/auth/invitation/passkey/begin", "POST /api/v1/auth/invitation/passkey/finish",
		"GET /api/v1/client-certificates/file", "POST /api/v1/join",
		"GET /api/v1/route-auth/service/{id}", "POST /api/v1/route-auth/pin",
		"POST /api/v1/route-auth/request-email-code", "POST /api/v1/route-auth/verify-email-code",
		// These ask for the token of the node.
		"POST /api/v1/nodes/enroll", "POST /api/v1/nodes/{id}/heartbeat", "POST /api/v1/nodes/{id}/wg-bootstrap",
		"GET /api/v1/nodes/{id}/tunnel-targets", "POST /api/v1/nodes/{id}/containers",
	}
	accountRoutes = []string{"GET /api/v1/me", "GET /api/v1/services"}
	browserRoutes = []string{"/api/v1/me/", "/api/v1/sessions", "/api/v1/route-auth/session-bridge-token"}
	// An admin needs a browser for these.
	adminBrowserRoutes = []string{"POST /api/v1/system/backup"}
)

func TestEveryRouteKeepsToItsRole(t *testing.T) {
	h := newPeopleHub(t)
	ctx := context.Background()
	h.cfg.MetricsPublic = false
	addService(t, h.Server, restricted("Private"))

	viewer, viewerLogin := addUser(t, h.Server, "viewer@example.com", domain.RoleViewer)
	_, closed := addUser(t, h.Server, "closed@example.com", domain.RoleAdmin)
	if err := h.db.Model(&domain.User{}).Where("email = ?", "closed@example.com").Update("active", false).Error; err != nil {
		t.Fatal(err)
	}
	signedOut, signedOutLogin := addUser(t, h.Server, "out@example.com", domain.RoleAdmin)
	if err := h.auth.RevokeAllUserSessions(ctx, signedOut.ID); err != nil {
		t.Fatal(err)
	}
	_, unfinished := addUser(t, h.Server, "new@example.com", domain.RoleAdmin)
	if err := h.db.Model(&domain.User{}).Where("email = ?", "new@example.com").Update("must_change_password", true).Error; err != nil {
		t.Fatal(err)
	}
	h.auth.InvalidateAll()

	apiToken := func(role string, creator *uint, change func(*domain.APIToken)) string {
		prefix, token, hash, err := auth.GenerateAPIToken()
		if err != nil {
			t.Fatal(err)
		}
		item := &domain.APIToken{Name: role, Prefix: prefix, TokenHash: hash, Role: role, CreatedByID: creator}
		if change != nil {
			change(item)
		}
		if err := h.apiTokens.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
		return token
	}
	past := time.Now().Add(-time.Minute)

	const (
		nobody = iota
		person
		script
		half
	)
	for _, who := range []struct {
		name, token string
		is          int
	}{
		{"nobody", "", nobody},
		{"deactivated admin", closed.Token, nobody},
		{"signed out admin", signedOutLogin.Token, nobody},
		{"admin who has to finish the account", unfinished.Token, half},
		{"viewer", viewerLogin.Token, person},
		{"viewer token of an admin", apiToken(domain.RoleViewer, &signedOut.ID, nil), script},
		{"token with an unknown role", apiToken("owner", &viewer.ID, nil), script},
		{"expired admin token", apiToken(domain.RoleAdmin, nil, func(item *domain.APIToken) { item.ExpiresAt = &past }), nobody},
		{"revoked admin token", apiToken(domain.RoleAdmin, nil, func(item *domain.APIToken) { item.RevokedAt = &past }), nobody},
	} {
		t.Run(who.name, func(t *testing.T) {
			for _, route := range allRoutes(t, h.Server) {
				kind := "admin"
				switch _, path, _ := strings.Cut(route, " "); {
				case slices.Contains(openRoutes, route):
					kind = "open"
				case slices.Contains(accountRoutes, route):
					kind = "account"
				case slices.ContainsFunc(browserRoutes, func(prefix string) bool { return strings.HasPrefix(path, prefix) }):
					kind = "browser"
				}
				if kind == "open" && route != "GET /metrics" || who.is == half && route == "POST /api/v1/me/bootstrap/dismiss" {
					continue
				}
				status, body := knock(t, h.Server, route, who.token)
				refused := status == stdhttp.StatusUnauthorized || status == stdhttp.StatusForbidden
				want := true
				switch {
				case who.is == person:
					want = kind == "admin" || route == "GET /metrics"
				case who.is == script:
					want = kind != "account"
				case who.is == half:
					if kind == "browser" || route == "GET /api/v1/me" || route == "GET /metrics" {
						continue
					}
				}
				if who.is == person && kind == "browser" {
					// Refusals here are about the request, not about the role.
					refused, want = strings.Contains(body, "insufficient permissions"), false
				}
				if refused != want {
					t.Errorf("%s (%s): %d %s", route, kind, status, body)
				}
				if who.is == nobody && status != stdhttp.StatusUnauthorized {
					t.Errorf("%s: %d instead of 401", route, status)
				}
			}
		})
	}

	admin := apiToken(domain.RoleAdmin, nil, nil)
	for _, route := range allRoutes(t, h.Server) {
		_, path, _ := strings.Cut(route, " ")
		browser := slices.Contains(adminBrowserRoutes, route) || slices.ContainsFunc(browserRoutes, func(prefix string) bool { return strings.HasPrefix(path, prefix) })
		if !browser {
			continue
		}
		if status, body := knock(t, h.Server, route, admin); status != stdhttp.StatusForbidden || !strings.Contains(body, "api_token_not_allowed") {
			t.Errorf("%s with the token of an admin: %d %s", route, status, body)
		}
	}
}

func allRoutes(t *testing.T, server *Server) []string {
	t.Helper()
	var routes []string
	if err := chi.Walk(server.Router().(chi.Routes), func(method, route string, _ stdhttp.Handler, _ ...func(stdhttp.Handler) stdhttp.Handler) error {
		routes = append(routes, method+" "+route)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(routes) < 200 {
		t.Fatalf("only %d routes", len(routes))
	}
	return routes
}

var routeParam = regexp.MustCompile(`\{[^}]+\}`)

func knock(t *testing.T, server *Server, route, token string) (int, string) {
	t.Helper()
	method, path, _ := strings.Cut(route, " ")
	path = routeParam.ReplaceAllString(path, "1")
	var rec *httptest.ResponseRecorder
	if path == "/metrics" {
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec = httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
	} else {
		rec = callAPI(t, server, method, path, "{}", token)
	}
	body := rec.Body.String()
	return rec.Code, body[:min(len(body), 200)]
}

func TestARequiredSecondFactorCannotBeSkipped(t *testing.T) {
	for _, mustChange := range []bool{false, true} {
		h := newPeopleHub(t)
		user, login := addUser(t, h.Server, "new@example.com", domain.RoleAdmin)
		if err := h.db.Model(user).Update("must_change_password", mustChange).Error; err != nil {
			t.Fatal(err)
		}
		if err := h.db.Model(&domain.AppSettings{}).Where("1 = 1").Update("require_mfa_for_admins", true).Error; err != nil {
			t.Fatal(err)
		}
		h.auth.InvalidateAll()
		h.want(stdhttp.StatusForbidden, "POST", "/me/bootstrap/dismiss", nil, login.Token, nil)
		h.want(stdhttp.StatusForbidden, "GET", "/users", nil, login.Token, nil)

		// The first setup was skipped before the second factor became required.
		if err := h.sessions.MarkBootstrapDismissed(context.Background(), login.Session.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		h.want(stdhttp.StatusForbidden, "GET", "/users", nil, login.Token, nil)
		var me struct {
			Dismissed bool `json:"bootstrap_dismissed"`
		}
		if h.want(stdhttp.StatusOK, "GET", "/me", nil, login.Token, &me); me.Dismissed {
			t.Errorf("must change password %v: the dashboard would not ask", mustChange)
		}
	}
}
