package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

func newSharingManager(t *testing.T, routes ...routing.RouteConfig) (*Manager, *auth.Service) {
	t.Helper()
	gate := newGate(t, ManagerOptions{}, routes...)
	return gate.manager, gate.auth
}

func TestSharedLinkOpensServicesThatNeedAnAccount(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "upstream-ok") }))
	defer upstream.Close()

	cases := map[string]routing.RouteConfig{
		"account":       {EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModeAuthenticated}},
		"group":         {EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedGroups: domain.JSONUintSlice{7}}},
		"sso":           {EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModeAuthenticated}, EffectiveMethod: domain.AccessMethodOIDCOnly},
		"pin":           {EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModeAuthenticated}, EffectiveMethod: domain.AccessMethodPIN},
		"allowed mails": {EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModeAuthenticated}, EffectiveMethod: domain.AccessMethodEmailCode, EffectiveMethodConfig: domain.JSONObject{"allowed_emails": []any{"lena@example.com"}}},
	}
	for name, route := range cases {
		t.Run(name, func(t *testing.T) {
			route.ID, route.ServiceID, route.ServiceName = "3", 3, "Photos"
			route.Host, route.Path, route.TargetURL = "photos.example.com", "/album", upstream.URL
			route.Service = domain.Service{ID: 3, Name: "Photos", Path: "/album"}
			route.AccessRules = []domain.AccessRule{{Name: "no admin", Action: domain.AccessRuleDeny, Paths: []string{"/album/admin"}}}
			manager, service := newSharingManager(t, route)
			link, err := service.IssueMagicLink(context.Background(), 3, time.Hour, auth.RequestMetadata{}, "")
			if err != nil {
				t.Fatal(err)
			}

			var cookies []*http.Cookie
			serve := func(method, path string) *httptest.ResponseRecorder {
				req := httptest.NewRequest(method, "https://photos.example.com"+path, nil)
				req.RemoteAddr = "203.0.113.5:12345"
				req.Header.Set("Accept", "text/html")
				for _, cookie := range cookies {
					req.AddCookie(cookie)
				}
				rec := httptest.NewRecorder()
				manager.Handler().ServeHTTP(rec, req)
				return rec
			}

			if rec := serve(http.MethodGet, "/album"); rec.Code == http.StatusOK {
				t.Fatal("the service is open without the link")
			}
			address := "/_portlyn/magic/" + link.Token + "?service=3"
			for range 2 {
				if rec := serve(http.MethodGet, address); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Photos was shared with you") || len(rec.Result().Cookies()) != 0 {
					t.Fatalf("a preview must not use the link up, got %d", rec.Code)
				}
			}
			opened := serve(http.MethodPost, address)
			if opened.Code != http.StatusSeeOther || opened.Header().Get("Location") != "/album" {
				t.Fatalf("open: %d to %q", opened.Code, opened.Header().Get("Location"))
			}
			cookies = opened.Result().Cookies()
			if rec := serve(http.MethodGet, "/album"); rec.Code != http.StatusOK || rec.Body.String() != "upstream-ok" {
				t.Fatalf("the link did not open the service: %d to %q", rec.Code, rec.Header().Get("Location"))
			}
			if rec := serve(http.MethodGet, "/album/admin"); rec.Code != http.StatusForbidden {
				t.Fatalf("a rule that refuses must win over the link, got %d", rec.Code)
			}
			cookies = nil
			if rec := serve(http.MethodPost, address); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "This link no longer works") {
				t.Fatalf("the link worked twice: %d", rec.Code)
			}
		})
	}
}

func TestSharedLinkIsNotUsedUpWhileTheServiceIsClosed(t *testing.T) {
	route := deliveredRoute("http://127.0.0.1:1", "/", domain.StoredDelivery{})
	route.Paused = true
	manager, service := newSharingManager(t, route)
	link, err := service.IssueMagicLink(context.Background(), route.ServiceID, time.Hour, auth.RequestMetadata{}, "")
	if err != nil {
		t.Fatal(err)
	}
	rec := ask(manager, http.MethodPost, "http://app.example.com/_portlyn/magic/"+link.Token)
	if rec.Code != http.StatusServiceUnavailable || len(rec.Result().Cookies()) != 0 {
		t.Errorf("paused: %d %v", rec.Code, rec.Result().Cookies())
	}
	if err := service.CheckMagicLink(context.Background(), route.ServiceID, link.Token, "203.0.113.5"); err != nil {
		t.Errorf("the link is used up: %v", err)
	}
}
