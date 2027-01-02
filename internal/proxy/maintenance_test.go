package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func requestFrom(target, from string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.RemoteAddr = from
	return req
}

func record(answer func(http.ResponseWriter)) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	answer(rec)
	return rec
}

func serve(m *Manager, req *http.Request) *httptest.ResponseRecorder {
	return record(func(w http.ResponseWriter) { m.Handler().ServeHTTP(w, req) })
}

func TestPausedAndMaintainedServicesAnswerWithAPage(t *testing.T) {
	calls := 0
	app := startApp(t, func(http.ResponseWriter, *http.Request) { calls++ })
	soon := time.Now().Add(30 * time.Minute)
	paused := deliveredRoute(app.URL, "/", domain.StoredDelivery{})
	paused.Paused = true
	maintained := deliveredRoute(app.URL, "/", domain.StoredDelivery{Maintenance: domain.Maintenance{On: true, Text: "New <disks>", Until: &soon, Networks: []string{"192.168.1.0/24"}}})

	m := newRuntimeManager(paused)
	if rec := ask(m, http.MethodGet, "http://app.example.com/"); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), `"code":"paused"`) {
		t.Errorf("paused: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	m = newRuntimeManager(maintained)
	rec := askWith(m, http.MethodGet, "http://app.example.com/", nil, map[string]string{"Accept": "text/html"})
	wait, _ := strconv.Atoi(rec.Header().Get("Retry-After"))
	if rec.Code != http.StatusServiceUnavailable || wait < 1700 || wait > 1800 {
		t.Errorf("maintenance: %d, retry after %d", rec.Code, wait)
	}
	for _, part := range []string{"svc is under maintenance", "New &lt;disks&gt;", "Expected back", `http-equiv="refresh"`} {
		if !strings.Contains(rec.Body.String(), part) {
			t.Errorf("%q is missing in %s", part, rec.Body)
		}
	}
	if calls != 0 {
		t.Fatalf("the app was asked %d times", calls)
	}
	req := requestFrom("http://app.example.com/", "192.168.1.9:1")
	if rec := serve(m, req); rec.Code != http.StatusOK || calls != 1 {
		t.Errorf("the own network does not get in: %d", rec.Code)
	}
}

func TestMaintenancePageWhileTheTargetIsDown(t *testing.T) {
	m := newRuntimeManager(deliveredRoute("http://127.0.0.1:1", "/", domain.StoredDelivery{Maintenance: domain.Maintenance{WhenDown: true, Text: "Back soon"}}))
	for range 2 {
		if rec := ask(m, http.MethodGet, "http://app.example.com/"); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "Back soon") {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		for range 3 {
			m.recordTargetFailure("http://127.0.0.1:1", timeoutError{})
		}
	}
}

func TestExpectedEndIsReadable(t *testing.T) {
	now := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	for end, want := range map[string]string{
		"2027-01-04T11:30:00Z": "Expected back at 12:30 CET",
		"2027-01-05T11:30:00Z": "Expected back on Tuesday at 12:30 CET",
		"2027-02-01T11:30:00Z": "Expected back on 2027-02-01 at 12:30 CET",
		"2027-01-04T09:00:00Z": "",
	} {
		until, _ := time.Parse(time.RFC3339, end)
		if got := maintenancePage(Route{Standby: standby{Maintenance: domain.Maintenance{Until: &until, Timezone: "Europe/Berlin"}}}, now).Note.in("en"); got != want {
			t.Errorf("%s: %q, want %q", end, got, want)
		}
	}
}

func TestRedirectServices(t *testing.T) {
	for _, c := range []struct {
		target, path string
		redirect     domain.ServiceRedirect
		sent, want   string
		status       int
	}{
		{"https://new.example.net", "/", domain.ServiceRedirect{KeepPath: true}, "/a%2Fb/c?x=1", "https://new.example.net/a%2Fb/c?x=1", 307},
		{"https://new.example.net/docs", "/old", domain.ServiceRedirect{KeepPath: true, Permanent: true}, "/old/page", "https://new.example.net/docs/page", 308},
		{"https://new.example.net/docs?ref=1", "/old", domain.ServiceRedirect{KeepPath: true}, "/old?x=1", "https://new.example.net/docs?ref=1&x=1", 307},
		{"https://new.example.net/docs", "/", domain.ServiceRedirect{}, "/any/thing?x=1", "https://new.example.net/docs", 307},
		{"https://new.example.net", "/", domain.ServiceRedirect{KeepPath: true}, "//evil.example/x", "https://new.example.net/evil.example/x", 307},
		{"//example.com", "/", domain.ServiceRedirect{KeepPath: true, Permanent: true}, "/a", "http://example.com/a", 308},
		{"http://app.example.com", "/", domain.ServiceRedirect{KeepPath: true}, "/a", "", 508},
	} {
		redirect := c.redirect
		m := newRuntimeManager(deliveredRoute(c.target, c.path, domain.StoredDelivery{Redirect: &redirect}))
		rec := ask(m, http.MethodGet, "http://app.example.com"+c.sent)
		if rec.Code != c.status || rec.Header().Get("Location") != c.want {
			t.Errorf("%+v: %d %q", c, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestPagesFollowTheSignInPage(t *testing.T) {
	look := lookOf(auth.Branding{Name: "Our home", LogoURL: "https://cdn.example.com/logo.svg", Background: "#ffffff", Button: "#00aa55", Text: "red}body{display:none"})
	req := requestFrom("http://app.example.com/", "203.0.113.5:1")
	source := &lookSource{auth: &auth.Service{}, look: look, until: time.Now().Add(time.Hour)}
	rec := record(func(w http.ResponseWriter) {
		writeVisitorPage(w, source.attach(req), http.StatusForbidden, visitorPage{Title: verbatim("Closed")})
	})
	page := rec.Body.String()
	for _, part := range []string{`src="https://cdn.example.com/logo.svg"`, `alt="Our home"`, "body{background:#ffffff}", "button{background:#00aa55}", "color-scheme:light"} {
		if !strings.Contains(page, part) {
			t.Errorf("%q is missing in %s", part, page)
		}
	}
	if strings.Contains(page, "display:none") {
		t.Error("a color can carry other styles")
	}
	if policy := rec.Header().Get("Content-Security-Policy"); !strings.HasSuffix(policy, "img-src https://cdn.example.com") {
		t.Errorf("policy %q", policy)
	}
	if plain := lookOf(auth.Branding{LogoURL: "javascript:alert(1)"}); plain != (pageLook{}) {
		t.Errorf("unexpected look %+v", plain)
	}
}

func TestOlderHubsDoNotFindThePausedServices(t *testing.T) {
	if key := NewRedisConfigCache(nil, "routes").key("App.example.com:443"); key == "routes:app.example.com" || !strings.HasSuffix(key, ":app.example.com") {
		t.Errorf("shared key %q", key)
	}
}

func TestPagesKeepTheirLookWhenAVisitorLeaves(t *testing.T) {
	gate := newGate(t, ManagerOptions{})
	if err := store.NewAppSettingsStore(gate.db).Upsert(t.Context(), &domain.AppSettings{AuthBrandName: "Our home"}); err != nil {
		t.Fatal(err)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	source := &lookSource{auth: gate.auth}
	if look := lookFor(source.attach(requestFrom("http://app.example.com/", "203.0.113.5:1").WithContext(gone))); look.Name != "Our home" {
		t.Errorf("look %+v", look)
	}
}
