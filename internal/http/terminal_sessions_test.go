package http

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestTerminalServicesNeverOpenWithoutAnAccount(t *testing.T) {
	box := func(change func(*domain.Service)) domain.Service {
		item := domain.Service{TargetURL: "ssh://192.168.1.20:22", Path: "/", AccessMode: domain.AccessModeAuthenticated, AuthPolicy: domain.AccessModeAuthenticated}
		change(&item)
		return item
	}
	if err := validateServiceSettings(box(func(*domain.Service) {})); err != nil {
		t.Fatal(err)
	}
	for name, item := range map[string]domain.Service{
		"public":           box(func(s *domain.Service) { s.AccessMode = domain.AccessModePublic }),
		"PIN":              box(func(s *domain.Service) { s.AccessMethod = domain.AccessMethodPIN }),
		"code by email":    box(func(s *domain.Service) { s.AccessMethod = domain.AccessMethodEmailCode }),
		"rule":             box(func(s *domain.Service) { s.AccessRules = domain.AccessRuleList{{Action: domain.AccessRuleAllow}} }),
		"path":             box(func(s *domain.Service) { s.Path = "/box" }),
		"password in it":   box(func(s *domain.Service) { s.TargetURL = "ssh://root:secret@192.168.1.20" }),
		"path on the host": box(func(s *domain.Service) { s.TargetURL = "vnc://192.168.1.20/screen" }),
	} {
		if err := validateServiceSettings(item); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestTerminalTargetsPassTheSameChecks(t *testing.T) {
	for target, fine := range map[string]bool{
		"ssh://192.168.1.20":       true,
		"VNC://192.168.1.20:5901":  true,
		"ssh://169.254.169.254:22": false,
		"ssh://":                   false,
		"ftp://192.168.1.20":       false,
	} {
		if err := validateServiceTargetURL(target); (err == nil) != fine {
			t.Errorf("%s: %v", target, err)
		}
	}
}

func TestTerminalSessionsAndHostKeyOverTheAPI(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	token := loginAsAdmin(t, server, "boxes@example.com", "StrongPass123!")
	ctx := context.Background()
	call := func(method, path string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1"+path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s: got %d %s, want %d", method, path, rec.Code, rec.Body.String(), status)
		}
		return rec.Body.String()
	}

	root := &domain.Domain{Name: "example.com"}
	if err := server.domains.Create(ctx, root); err != nil {
		t.Fatal(err)
	}
	box := &domain.Service{Name: "Box", DomainID: root.ID, Subdomain: "box", Path: "/", TargetURL: "ssh://192.168.1.20", TLSMode: "offload", AccessMode: domain.AccessModeAuthenticated}
	if err := server.services.Create(ctx, box); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/services/%d", box.ID)
	if body := call(http.MethodGet, path, http.StatusOK); !strings.Contains(body, `"kind":"ssh"`) {
		t.Fatalf("service %s", body)
	}
	call(http.MethodPost, path+"/magic-link", http.StatusBadRequest)

	if body := call(http.MethodGet, path+"/host-key", http.StatusOK); !strings.Contains(body, `"confirmed":false`) {
		t.Fatalf("host key %s", body)
	}
	if _, err := server.terminals.SaveHostKey(ctx, domain.ServiceHostKey{ServiceID: box.ID, Target: "192.168.1.20:22", Fingerprint: "SHA256:abc", ConfirmedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if body := call(http.MethodGet, path+"/host-key", http.StatusOK); !strings.Contains(body, "SHA256:abc") {
		t.Fatalf("host key %s", body)
	}
	call(http.MethodDelete, path+"/host-key", http.StatusNoContent)
	call(http.MethodDelete, path+"/host-key", http.StatusNotFound)

	now := time.Now().UTC()
	session := &domain.TerminalSession{ServiceID: box.ID, UserID: 1, UserEmail: "lena@example.com", StartedAt: now, SeenAt: now}
	if err := server.terminals.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	if body := call(http.MethodGet, fmt.Sprintf("/terminal-sessions?service_id=%d", box.ID), http.StatusOK); !strings.Contains(body, "lena@example.com") {
		t.Fatalf("sessions %s", body)
	}
	if body := call(http.MethodGet, "/terminal-sessions?service_id=99", http.StatusOK); strings.TrimSpace(body) != "[]" {
		t.Fatalf("sessions of another service %s", body)
	}
	call(http.MethodDelete, fmt.Sprintf("/terminal-sessions/%d", session.ID), http.StatusNoContent)
	if open, err := server.terminals.TouchSession(ctx, session.ID, now); err != nil || open {
		t.Fatalf("the session goes on: %v %v", open, err)
	}
	call(http.MethodDelete, "/terminal-sessions/99", http.StatusNotFound)
}
