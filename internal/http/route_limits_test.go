package http

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
)

func callFrom(t *testing.T, server *Server, address, path, body string) int {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewBufferString(body))
	csrf := mustIssueCSRFToken(t, server)
	req.RemoteAddr = address
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	return rec.Code
}

func TestOneClientCannotFloodTheMailServer(t *testing.T) {
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) {
		cfg.AuthRateLimit = config.RateLimitConfig{LoginAttempts: 3, Window: time.Minute}
	})
	defer cleanup()
	service := addService(t, server, domain.Service{Name: "Wiki", AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodEmailCode, AccessMethodConfig: domain.JSONObject{"allowed_email_domain": "example.com"}, Enabled: true})
	ask := func(address, email string) int {
		return callFrom(t, server, address, "/api/v1/route-auth/request-email-code", fmt.Sprintf(`{"service_id":%d,"email":%q}`, service.ID, email))
	}
	for i := range 3 {
		if code := ask("203.0.113.5:1", fmt.Sprintf("user%d@example.com", i)); code != http.StatusOK {
			t.Fatalf("request %d: %d", i+1, code)
		}
	}
	for _, email := range []string{"user9@example.com", "eve@example.org"} {
		if code := ask("203.0.113.5:1", email); code != http.StatusTooManyRequests {
			t.Fatalf("%s: %d", email, code)
		}
	}
	if code := ask("198.51.100.7:1", "user9@example.com"); code != http.StatusOK {
		t.Fatalf("somebody else: %d", code)
	}
}

func TestPINGuessesFromOneIPv6ConnectionCountTogether(t *testing.T) {
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) {
		cfg.AuthRateLimit = config.RateLimitConfig{LoginAttempts: 3, Window: time.Minute}
	})
	defer cleanup()
	pin, err := cheapHash("4711")
	if err != nil {
		t.Fatal(err)
	}
	service := addService(t, server, domain.Service{Name: "Wiki", AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN, AccessMethodConfig: domain.JSONObject{"pin_hash": pin}, Enabled: true})
	guess := func(address string) int {
		return callFrom(t, server, address, "/api/v1/route-auth/pin", fmt.Sprintf(`{"service_id":%d,"pin":"0000"}`, service.ID))
	}
	for i := range 3 {
		if code := guess(fmt.Sprintf("[2001:db8:1:2::%d]:1", i+1)); code != http.StatusUnauthorized {
			t.Fatalf("guess %d: %d", i+1, code)
		}
	}
	if code := guess("[2001:db8:1:2:ffff::9]:1"); code != http.StatusTooManyRequests {
		t.Fatalf("another address of the same connection guesses on: %d", code)
	}
	if code := guess("[2001:db8:1:3::1]:1"); code != http.StatusUnauthorized {
		t.Fatalf("somebody else is locked out: %d", code)
	}
}

func TestAHouseholdOpensManyServicesInARow(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	service := addService(t, server, domain.Service{Name: "Wiki", AccessMode: domain.AccessModeAuthenticated, Enabled: true})
	path := fmt.Sprintf("/api/v1/route-auth/service/%d", service.ID)
	for i := range 200 {
		if code := callAPI(t, server, http.MethodGet, path, "", "").Code; code != http.StatusOK {
			t.Fatalf("visit %d: %d", i+1, code)
		}
	}
}
