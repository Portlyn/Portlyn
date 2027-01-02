package http

import (
	"net/http"
	"testing"

	"portlyn/internal/domain"
)

// An entry of a file is complete, what it leaves out goes back to its default.
func TestAFileSetsBackWhatItLeavesOut(t *testing.T) {
	h := &hub{Server: newSetupTestServer(t), t: t}
	_, login := addUser(t, h.Server, "root@example.com", domain.RoleAdmin)
	send := func(method, path string, body map[string]any) {
		t.Helper()
		status := http.StatusCreated
		if method == http.MethodPatch {
			status = http.StatusOK
		}
		h.want(status, method, path, body, login.Token, nil)
	}
	send(http.MethodPost, "/domains", map[string]any{"name": "example.com", "type": "root", "www_redirect": "to_bare"})
	send(http.MethodPost, "/networks", map[string]any{"name": "Home", "kind": "addresses", "addresses": []string{"203.0.113.0/24"}})
	send(http.MethodPost, "/services", map[string]any{
		"name": "photos", "domain_id": 1, "path": "/", "tls_mode": "offload", "stays_open": true, "devices_only": true,
		"targets":       []map[string]any{{"url": "http://10.0.0.5"}, {"url": "http://10.0.0.6", "mac": "00:11:22:33:44:55"}},
		"delivery":      map[string]any{"maintenance": map[string]any{"on": true, "networks": []string{"network:Home"}}, "upload_mb": 7},
		"access_policy": map[string]any{"access_mode": "authenticated"}, "access_method_config": map[string]any{"client_cert": "required"},
		"access_rules": []map[string]any{{"action": "deny", "sources": []string{"!network:Home"}, "methods": []string{"POST"}}},
	})
	exported, err := h.ExportSetup(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if result := applySetup(t, h.Server, string(exported), SetupOptions{File: "portlyn.yaml"}); len(result.Changes) != 0 {
		t.Fatalf("the own export changes something: %s\n%s", setupWords(result), exported)
	}
	applySetup(t, h.Server, `
services:
  - name: photos
    domain: example.com
    target_url: http://10.0.0.5
    access_message: Hello
`, SetupOptions{File: "portlyn.yaml"})
	after, err := h.services.GetByID(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.AllTargets()) != 1 || after.Delivery.Maintenance.On || after.Delivery.UploadMB != 0 || after.StaysOpen || len(after.AccessRules) != 0 {
		t.Errorf("something stayed: %+v", after)
	}
	if demand := domain.ClientCertDemand(after.AccessMethod, after.AccessMethodConfig); demand != "" {
		t.Errorf("a certificate is still %s", demand)
	}
}
