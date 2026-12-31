package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/config"
)

func newAddressServer(t *testing.T, fixed bool) (*Server, func(method, path, host, remote, body string) int) {
	t.Helper()
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) {
		cfg.AllowInsecureDevMode = false
		cfg.ExposeAuthTokens = true
		cfg.OTP.ResponseIncludesCode = false
		cfg.TrustedProxyCIDRs = []string{"127.0.0.1/32"}
		cfg.FrontendBaseURL = "https://portlyn.example.com"
		cfg.FrontendBaseURLDefault = !fixed
	})
	t.Cleanup(cleanup)
	token := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	if err := server.appSettings.SetDashboardTemporaryHost(t.Context(), "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	server.ApplyDashboardAddress(t.Context())
	return server, func(method, path, host, remote, body string) int {
		request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("X-Forwarded-Host", host)
		request.RemoteAddr = remote
		answer := httptest.NewRecorder()
		server.Router().ServeHTTP(answer, request)
		return answer.Code
	}
}

func temporaryHostOf(t *testing.T, server *Server) string {
	t.Helper()
	settings, err := server.appSettings.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return settings.DashboardTemporaryHost
}

func TestTemporaryHostClosesAtTheRealAddress(t *testing.T) {
	server, request := newAddressServer(t, false)
	request(http.MethodGet, "/api/v1/me", "203.0.113.9", "127.0.0.1:4000", "")
	request(http.MethodGet, "/api/v1/me", "portlyn.example.com", "198.51.100.7:4000", "")
	if got := temporaryHostOf(t, server); got != "203.0.113.9" {
		t.Fatalf("closed too early: %q", got)
	}
	if code := request(http.MethodGet, "/api/v1/me", "portlyn.example.com", "127.0.0.1:4000", ""); code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	if got := temporaryHostOf(t, server); got != "" {
		t.Fatalf("still open: %q", got)
	}
}

func TestPasskeysOnlyAtTheRealAddress(t *testing.T) {
	for _, item := range []struct {
		fixed bool
		host  string
		want  string
	}{
		{false, "203.0.113.9", `"passkeys_here":false`},
		{false, "127.0.0.1", `"passkeys_here":false`},
		{false, "portlyn.example.com", `"passkeys_here":true`},
		{true, "203.0.113.9", `"passkeys_here":false`},
		{true, "127.0.0.1", `"passkeys_here":true`},
	} {
		server, _ := newAddressServer(t, item.fixed)
		request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil)
		request.Header.Set("X-Forwarded-Host", item.host)
		request.RemoteAddr = "127.0.0.1:4000"
		answer := httptest.NewRecorder()
		server.Router().ServeHTTP(answer, request)
		if !strings.Contains(answer.Body.String(), item.want) {
			t.Errorf("%s, fixed %t: %s", item.host, item.fixed, answer.Body)
		}
	}
}

func TestDashboardMovesWithoutARestart(t *testing.T) {
	server, request := newAddressServer(t, false)
	if code := request(http.MethodPatch, "/api/v1/settings/auth", "portlyn.example.com", "127.0.0.1:4000", `{"frontend_base_url":"https://new.example.com"}`); code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	if got := server.nodeAgentAPIBaseHint(); got != "https://new.example.com" {
		t.Fatalf("still at %q", got)
	}
	if got := temporaryHostOf(t, server); got != "portlyn.example.com" {
		t.Fatalf("the address in use is closed, only %q is open", got)
	}
}

func TestAVariableFixesTheAddress(t *testing.T) {
	server, request := newAddressServer(t, true)
	if code := request(http.MethodPatch, "/api/v1/settings/auth", "portlyn.example.com", "127.0.0.1:4000", `{"frontend_base_url":"https://new.example.com"}`); code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	if got := server.dashboardURL(); got != "https://portlyn.example.com" {
		t.Fatalf("moved to %q", got)
	}
}

func TestNodesUseTheAddressOfAHubWithoutHTTPS(t *testing.T) {
	for require, want := range map[bool]string{true: "https://192.168.1.5:8000", false: "http://192.168.1.5:8000"} {
		server, cleanup := newIntegrationServer(t, func(cfg *config.Config) {
			cfg.FrontendBaseURL, cfg.AllowInsecureDevMode, cfg.NodeRequireHTTPS = "http://192.168.1.5:8000", false, require
		})
		if got := server.nodeAgentAPIBaseHint(); got != want {
			t.Errorf("HTTPS required %v: got %q", require, got)
		}
		cleanup()
	}
}
