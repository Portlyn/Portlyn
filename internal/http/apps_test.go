package http

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestMyApps(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	admin := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	viewer := loginAsAdmin(t, server, "lena@example.com", "StrongPass123!")
	if err := server.db.Model(&domain.User{}).Where("email = ?", "lena@example.com").Update("role", domain.RoleViewer).Error; err != nil {
		t.Fatal(err)
	}
	call := func(token, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		return rec
	}
	site := domain.Domain{Name: "example.com", Type: "root"}
	if err := server.db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	add := func(name, mode string, enabled bool) uint {
		item := domain.Service{Name: name, DomainID: site.ID, Subdomain: strings.ToLower(name), Path: "/", TargetURL: "http://127.0.0.1:1", AccessMode: mode, AccessMethod: domain.AccessMethodSession}
		if err := server.db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		if err := server.db.Model(&item).Update("enabled", enabled).Error; err != nil {
			t.Fatal(err)
		}
		return item.ID
	}
	photos := add("photos", domain.AccessModeAuthenticated, true)
	add("Books", domain.AccessModePublic, true)
	paused := add("Paused", domain.AccessModePublic, false)
	secret := add("Secret", domain.AccessModeRestricted, true)

	apps := func(token string) []myApp {
		t.Helper()
		rec := call(token, http.MethodGet, "/me/apps", "")
		var body struct{ Apps []myApp }
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		return body.Apps
	}
	if got := apps(viewer); len(got) != 2 || got[0].Name != "Books" || got[1].Host != "photos.example.com" || got[1].Pinned {
		t.Fatalf("%+v", got)
	}
	for path, code := range map[string]int{
		fmt.Sprintf("/me/apps/%d/pin", photos): http.StatusNoContent,
		fmt.Sprintf("/me/apps/%d/pin", secret): http.StatusNotFound,
		fmt.Sprintf("/me/apps/%d/pin", paused): http.StatusNotFound,
		"/me/apps/999/pin":                     http.StatusNotFound,
	} {
		if rec := call(viewer, http.MethodPut, path, `{"pinned":true}`); rec.Code != code {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}
	if rec := call(viewer, http.MethodPost, fmt.Sprintf("/me/apps/%d/opened", photos), ""); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if got := apps(viewer); !got[1].Pinned || got[1].OpenedAt == nil {
		t.Fatalf("not remembered: %+v", got[1])
	}
	for _, app := range apps(admin) {
		if app.Pinned || app.OpenedAt != nil {
			t.Fatalf("somebody else's choice: %+v", app)
		}
	}
	if err := server.services.Delete(t.Context(), photos); err != nil {
		t.Fatal(err)
	}
	var left int64
	server.db.Model(&domain.AppShortcut{}).Count(&left)
	if left != 0 {
		t.Fatalf("%d shortcuts of a deleted service", left)
	}
}

func TestAppsSayWhatTheyNeed(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	token := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	site := domain.Domain{Name: "example.com", Type: "root"}
	if err := server.db.Create(&site).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	want := map[string]string{"Open": "", "Devices": "device", "Certificate": "certificate", "Both ways": "", "Asleep": ""}
	for name, item := range map[string]domain.Service{
		"Open":        {},
		"Devices":     {DevicesOnly: true},
		"Certificate": {AccessMethodConfig: domain.JSONObject{domain.ClientCertKey: domain.ClientCertRequired}},
		"Both ways":   {AccessMethodConfig: domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}},
		"Asleep":      {},
	} {
		item.Name, item.DomainID, item.Subdomain, item.Path, item.Enabled = name, site.ID, strings.Fields(strings.ToLower(name))[0], "/", true
		item.TargetURL, item.AccessMode, item.AccessMethod, item.LastDeployedAt = "http://127.0.0.1:1", domain.AccessModeAuthenticated, domain.AccessMethodSession, &now
		if err := server.db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		if name == "Asleep" {
			target := domain.ServiceTarget{ServiceID: item.ID, URL: item.TargetURL, MAC: "02:00:00:00:00:01", WokenAt: &now}
			if err := server.db.Create(&target).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me/apps", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	var body struct{ Apps []myApp }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Apps) != len(want) {
		t.Fatalf("%v %s", err, rec.Body)
	}
	for _, app := range body.Apps {
		if app.Needs != want[app.Name] || app.Asleep != (app.Name == "Asleep") || app.Asleep && app.Down {
			t.Errorf("%+v", app)
		}
	}
}
