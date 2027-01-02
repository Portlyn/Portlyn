package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"portlyn/internal/audit"
	"portlyn/internal/domain"
)

type auditSink struct{ events []audit.AuditEvent }

func (s *auditSink) WriteEvent(_ context.Context, event audit.AuditEvent) error {
	s.events = append(s.events, event)
	return nil
}

func TestServiceKeysOverTheAPI(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	admin := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	service := addService(t, server, domain.Service{Name: "Photos"})
	other := addService(t, server, domain.Service{Name: "Wiki"})
	path := fmt.Sprintf("/api/v1/services/%d/keys", service.ID)
	sink := &auditSink{}
	server.audit = audit.NewLogger(sink)

	rec := callAPI(t, server, http.MethodPost, path, `{"name":" Phone ","expires_in_days":30,"paths":["/api"],"methods":["get","GET","head"],"in_address":true}`, admin)
	var created createServiceKeyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if created.Name != "Phone" || !strings.HasPrefix(created.Key, created.Prefix+"_") || created.Status != "active" || !created.InAddress || strings.Join(created.Methods, " ") != "GET HEAD" || created.ExpiresAt == nil {
		t.Fatalf("%+v", created)
	}

	secret := strings.TrimPrefix(created.Key, created.Prefix)
	list := callAPI(t, server, http.MethodGet, path, "", admin)
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), created.Prefix) || strings.Contains(list.Body.String(), secret) || strings.Contains(list.Body.String(), "hash") {
		t.Fatalf("%d %s", list.Code, list.Body)
	}
	var row domain.ServiceKey
	if err := server.db.First(&row).Error; err != nil || row.KeyHash == "" || strings.Contains(row.KeyHash, secret) {
		t.Fatalf("%+v %v", row, err)
	}
	written, err := json.Marshal(sink.events)
	if err != nil || len(sink.events) != 1 || !strings.Contains(string(written), "Phone") || strings.Contains(string(written), secret) {
		t.Fatalf("%s %v", written, err)
	}

	for name, body := range map[string]string{
		"no name":      `{"name":"  "}`,
		"blank path":   `{"name":"x","paths":[" "]}`,
		"loose path":   `{"name":"x","paths":["api"]}`,
		"dot path":     `{"name":"x","paths":["/api/../admin"]}`,
		"query":        `{"name":"x","paths":["/api?x=1"]}`,
		"no method":    `{"name":"x","methods":["G T"]}`,
		"blank method": `{"name":"x","methods":[""]}`,
	} {
		if rec := callAPI(t, server, http.MethodPost, path, body, admin); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, rec.Code)
		}
	}

	_, viewer := addUser(t, server, "lena@example.com", domain.RoleViewer)
	if rec := callAPI(t, server, http.MethodGet, path, "", viewer.Token); rec.Code != http.StatusForbidden {
		t.Fatalf("viewers see keys: %d", rec.Code)
	}

	if rec := callAPI(t, server, http.MethodDelete, fmt.Sprintf("/api/v1/services/%d/keys/%d", other.ID, created.ID), "", admin); rec.Code != http.StatusNotFound {
		t.Fatalf("a key was revoked through another service: %d", rec.Code)
	}
	if rec := callAPI(t, server, http.MethodDelete, fmt.Sprintf("%s/%d", path, created.ID), "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if list := callAPI(t, server, http.MethodGet, path, "", admin); strings.TrimSpace(list.Body.String()) != "[]" {
		t.Fatalf("%s", list.Body)
	}
}
