package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"software.sslmate.com/src/go-pkcs12"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
)

func TestClientCertificatesFromStartToEnd(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	admin := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if !strings.Contains(path, "/file?") {
			req.Header.Set("Authorization", "Bearer "+admin)
		}
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		return rec
	}

	rec := call(http.MethodPost, "/api/v1/client-certificates", map[string]any{"name": "Lena's phone"})
	var made createdClientCertificateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &made); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	_, leaf, err := pkcs12.Decode(made.File, made.Password)
	if err != nil || clientcert.Fingerprint(leaf) != made.Fingerprint {
		t.Fatalf("%v", err)
	}
	link := strings.TrimPrefix(made.FileURL, server.cfg.FrontendBaseURL)
	if rec := call(http.MethodGet, link, nil); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), made.File) || rec.Header().Get("Content-Type") != "application/x-pkcs12" {
		t.Fatalf("the link for the phone: %d", rec.Code)
	}
	if rec := call(http.MethodGet, link+"x", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("a wrong link: %d", rec.Code)
	}

	list := call(http.MethodGet, "/api/v1/client-certificates", nil).Body.String()
	authorities := call(http.MethodGet, "/api/v1/client-authorities", nil).Body.String()
	if !strings.Contains(list, `"status":"active"`) || strings.Contains(list, made.Password) || strings.Contains(list+authorities, "ncrypted") || strings.Contains(authorities, "PRIVATE") || !strings.Contains(authorities, `"can_sign":true`) {
		t.Fatalf("%s %s", list, authorities)
	}

	site := domain.Domain{Name: "example.com", Type: "root"}
	if err := server.db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	service := domain.Service{Name: "photos", DomainID: site.ID, Path: "/", TargetURL: "http://127.0.0.1:1", AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodClientCert, Enabled: true, LastDeployedAt: &now}
	if err := server.db.Create(&service).Error; err != nil {
		t.Fatal(err)
	}
	decision := func(id uint) string {
		var answer explainResponse
		_ = json.Unmarshal(call(http.MethodPost, "/api/v1/services/1/explain", map[string]any{"client_certificate_id": id}).Body.Bytes(), &answer)
		return answer.Decision
	}
	if without, with := decision(0), decision(made.ID); without != "deny_client_certificate" || with != "allowed" {
		t.Fatalf("explain: %q and %q", without, with)
	}

	if rec := call(http.MethodPost, "/api/v1/client-certificates/1/revoke", nil); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", rec.Code)
	}
	if rec := call(http.MethodGet, link, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("the link of a revoked certificate: %d", rec.Code)
	}
	if got := decision(made.ID); got != "deny_client_certificate" {
		t.Fatalf("explain after revoking: %q", got)
	}

	if rec := call(http.MethodPost, "/api/v1/client-authorities", map[string]any{"certificate_pem": "nothing"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("a broken authority: %d", rec.Code)
	}
}

func TestClientCertDemandIsKeptUnlessChanged(t *testing.T) {
	required, off := domain.ClientCertRequired, ""
	config := buildAccessMethodConfig("session", accessMethodConfigRequest{ClientCert: &required}, nil)
	if config = buildAccessMethodConfig("session", accessMethodConfigRequest{}, config); config[domain.ClientCertKey] != required {
		t.Fatalf("lost by a change that does not name it: %v", config)
	}
	if config = buildAccessMethodConfig("email_code", accessMethodConfigRequest{Hint: "x"}, config); config[domain.ClientCertKey] != required {
		t.Fatalf("lost with another method: %v", config)
	}
	if shown := sanitizeAccessMethodConfig("email_code", config); shown[domain.ClientCertKey] != required {
		t.Fatalf("not shown: %v", shown)
	}
	if config = buildAccessMethodConfig("email_code", accessMethodConfigRequest{ClientCert: &off}, config); config[domain.ClientCertKey] != nil {
		t.Fatalf("not turned off: %v", config)
	}
	validate := newRequestValidator()
	wrong := "maybe"
	for value, ok := range map[*string]bool{&required: true, &off: true, &wrong: false, nil: true} {
		if err := validate.Struct(accessMethodConfigRequest{ClientCert: value}); (err == nil) != ok {
			t.Errorf("%v: %v", value, err)
		}
	}
}

func TestFirstCertificatesShareOneAuthority(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	admin := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	create := func(name string) int {
		raw, _ := json.Marshal(map[string]string{"name": name})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/client-certificates", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+admin)
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		return rec.Code
	}
	var wait sync.WaitGroup
	for range 5 {
		wait.Go(func() {
			if code := create("phone"); code != http.StatusCreated {
				t.Errorf("got %d", code)
			}
		})
	}
	wait.Wait()
	if items, err := server.clientCerts.Authorities(t.Context()); err != nil || len(items) != 1 {
		t.Fatalf("%d authorities, %v", len(items), err)
	}
	if code := create("a\x00b"); code != http.StatusBadRequest {
		t.Fatalf("a name that PostgreSQL cannot store: %d", code)
	}
}
