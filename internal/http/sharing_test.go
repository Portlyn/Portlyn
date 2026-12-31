package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

func TestSharedLinksAndVisitsOfAService(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	token := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	hash, err := cheapHash("4711")
	if err != nil {
		t.Fatal(err)
	}
	site := &domain.Domain{Name: "example.com", Type: "root"}
	if err := server.domains.Create(ctx, site); err != nil {
		t.Fatal(err)
	}
	photos := &domain.Service{Name: "Photos", DomainID: site.ID, Subdomain: "photos", Path: "/", TargetURL: "http://127.0.0.1:9000", TLSMode: "auto", Enabled: true,
		AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN, AccessMethodConfig: domain.JSONObject{"pin_hash": hash}}
	if err := server.services.Create(ctx, photos); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, want int, into any) {
		t.Helper()
		req := httptest.NewRequest(method, fmt.Sprintf("/api/v1/services/%d/%s", photos.ID, path), strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s %s: got %d %s", method, path, body, rec.Code, rec.Body.String())
		}
		if into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, body := range []string{
		"", `{"max_uses":-1}`, `{"max_uses":1001}`, `{"expire_at":"2027-01-01T00:00:00Z"}`, `{"name":"` + strings.Repeat("x", 101) + `"}`,
		`{"expires_at":"` + time.Now().Add(-time.Minute).Format(time.RFC3339) + `"}`,
	} {
		call(http.MethodPost, "links", body, http.StatusBadRequest, nil)
	}
	var one, many sharedLinkResponse
	call(http.MethodPost, "links", `{"name":" Lena "}`, http.StatusCreated, &one)
	end := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	call(http.MethodPost, "links", `{"name":"Party","max_uses":0,"expires_at":"`+end.Format(time.RFC3339)+`"}`, http.StatusCreated, &many)
	if one.Name != "Lena" || one.MaxUses != 1 || one.ExpiresAt != nil || many.MaxUses != 0 || !many.ExpiresAt.Equal(end) {
		t.Fatalf("%+v %+v", one, many)
	}
	prefix := "http://photos.example.com:3000/_portlyn/magic/"
	secret, ok := strings.CutPrefix(many.URL, prefix)
	if !ok {
		t.Fatalf("got %q", many.URL)
	}
	secret, _, _ = strings.Cut(secret, "?")

	call(http.MethodPost, "magic-link", `{"ttl_seconds":59}`, http.StatusBadRequest, nil)
	call(http.MethodPost, "magic-link", "", http.StatusCreated, nil)
	call(http.MethodPost, "magic-link", `{"ttl_seconds":60,"label":"old way"}`, http.StatusCreated, nil)

	visitor := auth.Visitor{RequestMetadata: auth.RequestMetadata{RemoteAddr: "203.0.113.5", UserAgent: "Firefox/1"}, Country: "DE"}
	enter := func(method, email, pinHash string) {
		t.Helper()
		grant := auth.RouteGrant{ServiceID: photos.ID, Method: method, Email: email, PINFingerprint: server.auth.PINFingerprint(pinHash)}
		if err := server.auth.StartVisit(ctx, httptest.NewRecorder(), grant, visitor); err != nil {
			t.Fatal(err)
		}
	}
	if err := server.auth.OpenMagicLink(ctx, httptest.NewRecorder(), photos.ID, secret, visitor); err != nil {
		t.Fatal(err)
	}
	enter(domain.AccessMethodPIN, "", hash)
	enter(domain.AccessMethodPIN, "", "an older PIN")
	enter(domain.AccessMethodEmailCode, "lena@example.com", "")

	var links []domain.SharedLink
	call(http.MethodGet, "links", "", http.StatusOK, &links)
	if len(links) != 4 || links[2].Uses != 1 || links[2].LastUsedAt == nil {
		t.Fatalf("%+v", links)
	}
	var visits []visitResponse
	call(http.MethodGet, "visits", "", http.StatusOK, &visits)
	if len(visits) != 2 {
		t.Fatalf("only the link and the current PIN let people in: %+v", visits)
	}
	for _, visit := range visits {
		if visit.Country != "DE" || visit.RemoteAddr != "203.0.113.5" || visit.Own {
			t.Fatalf("%+v", visit)
		}
	}

	call(http.MethodDelete, fmt.Sprintf("links/%d", many.ID), "", http.StatusNoContent, nil)
	call(http.MethodDelete, fmt.Sprintf("links/%d", many.ID), "", http.StatusNotFound, nil)
	visits = nil
	call(http.MethodGet, "visits", "", http.StatusOK, &visits)
	if len(visits) != 1 || visits[0].Method != domain.AccessMethodPIN {
		t.Fatalf("%+v", visits)
	}
	call(http.MethodDelete, "visits/"+visits[0].ID, "", http.StatusNoContent, nil)
	call(http.MethodDelete, "visits/"+visits[0].ID, "", http.StatusNotFound, nil)

	key := &domain.ServiceKey{ServiceID: photos.ID, Name: "Player", Prefix: "abc", KeyHash: "x"}
	if err := server.db.Create(key).Error; err != nil {
		t.Fatal(err)
	}
	id, err := server.auth.SeeSource(ctx, auth.VisitSource{Method: domain.VisitMethodKey, ID: key.ID, Name: key.Name}, photos.ID, nil, auth.Visitor{})
	if err != nil {
		t.Fatal(err)
	}
	visits = nil
	call(http.MethodGet, "visits", "", http.StatusOK, &visits)
	if len(visits) != 1 || visits[0].ID != id || visits[0].SourceName != "Player" {
		t.Fatalf("%+v", visits)
	}
	call(http.MethodDelete, "visits/"+id, "", http.StatusConflict, nil)
	call(http.MethodDelete, fmt.Sprintf("keys/%d", key.ID), "", http.StatusNoContent, nil)
	call(http.MethodDelete, "visits/"+id, "", http.StatusNotFound, nil)
}

func TestVisitsWithAccountsFollowTheAccessOfToday(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	viewer := &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
	if err := server.users.Create(ctx, viewer); err != nil {
		t.Fatal(err)
	}
	const account, device, key, certificate = domain.VisitMethodAccount, domain.VisitMethodDevice, domain.VisitMethodKey, domain.VisitMethodCertificate
	public := domain.Service{AccessMode: domain.AccessModePublic}
	everybody := domain.Service{AccessMode: domain.AccessModeAuthenticated}
	admins := domain.Service{AccessMode: domain.AccessModeRestricted, AllowedRoles: domain.JSONStringSlice{domain.RoleAdmin}}
	pin := domain.Service{AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN}
	noDevices := domain.Service{AccessMode: domain.AccessModeAuthenticated, DeviceSignInDisabled: true}
	certificates := domain.Service{AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodClientCert}
	adminCertificates := admins
	adminCertificates.AccessMethod = domain.AccessMethodClientCert
	for name, tt := range map[string]struct {
		method  string
		service domain.Service
		want    bool
	}{
		"account":                      {account, everybody, true},
		"admins":                       {account, admins, false},
		"sso":                          {account, domain.Service{AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodOIDCOnly}, false},
		"PIN by now":                   {account, pin, false},
		"device":                       {device, everybody, true},
		"device, admins":               {device, admins, false},
		"device, PIN by now":           {device, pin, false},
		"device, not wanted":           {device, noDevices, false},
		"key":                          {key, admins, true},
		"key, public by now":           {key, public, false},
		"certificate":                  {certificate, certificates, true},
		"certificate, admins":          {certificate, adminCertificates, false},
		"certificate, no longer asked": {certificate, everybody, false},
	} {
		visit := domain.Visit{Method: tt.method, UserID: &viewer.ID}
		if got, err := server.visitAllowed(ctx, tt.service, visit, map[uint]bool{}); err != nil || got != tt.want {
			t.Errorf("%s: %t, %v", name, got, err)
		}
	}
}
