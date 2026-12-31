package proxy

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/lockdown"
	"portlyn/internal/routing"
)

type memoryLockdown struct{ state domain.Lockdown }

func (m *memoryLockdown) Get(context.Context) (domain.Lockdown, error) { return m.state, nil }

func (m *memoryLockdown) Set(_ context.Context, active bool, by string) (domain.Lockdown, bool, error) {
	changed := m.state.Active != active
	m.state = domain.Lockdown{Active: active, ChangedBy: by}
	return m.state, changed, nil
}

func newSwitch(t *testing.T) *lockdown.Switch {
	t.Helper()
	lock, err := lockdown.New(context.Background(), &memoryLockdown{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return lock
}

func turn(t *testing.T, lock *lockdown.Switch, active bool) {
	t.Helper()
	if _, _, err := lock.Set(context.Background(), active, "test"); err != nil {
		t.Fatal(err)
	}
}

func TestLockdownLeavesOnlyPeopleWithAnAccount(t *testing.T) {
	target := echo(t)
	route := func(id uint, name string, change func(*routing.RouteConfig)) routing.RouteConfig {
		config := protectedRoute(target)
		config.ID, config.ServiceID, config.Service.ID, config.Host = name, id, id, name+".other.test"
		config.EffectivePolicy.AccessMode = domain.AccessModePublic
		change(&config)
		return config
	}
	lock := newSwitch(t)
	gate := newGate(t, ManagerOptions{Lockdown: lock},
		route(11, "public", func(*routing.RouteConfig) {}),
		route(12, "status", func(c *routing.RouteConfig) { c.Service.StaysOpen = true }),
		route(13, "rule", func(c *routing.RouteConfig) {
			c.EffectivePolicy.AccessMode = domain.AccessModeAuthenticated
			c.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleAllow}}
		}),
		route(14, "pin", func(c *routing.RouteConfig) {
			c.EffectiveMethod = domain.AccessMethodPIN
			c.EffectiveMethodConfig = domain.JSONObject{"pin_hash": "hash"}
		}),
		route(15, "shared", func(c *routing.RouteConfig) { c.EffectivePolicy.AccessMode = domain.AccessModeAuthenticated }),
	)
	cookieFor := func(grant auth.RouteGrant) *http.Cookie {
		rec := httptest.NewRecorder()
		if err := gate.auth.SetRouteAccessCookie(rec, grant); err != nil {
			t.Fatal(err)
		}
		return rec.Result().Cookies()[0]
	}
	pin := cookieFor(auth.RouteGrant{ServiceID: 14, Method: domain.AccessMethodPIN, PINFingerprint: gate.auth.PINFingerprint("hash")})
	link := cookieFor(auth.RouteGrant{ServiceID: 15, Method: sharedLinkMethod})
	preflight := http.Header{"Origin": {"https://elsewhere.test"}, "Access-Control-Request-Method": {"GET"}}

	check := func(when string, want map[string]int) {
		t.Helper()
		got := map[string]int{
			"public":    gate.serve(http.MethodGet, "https://public.other.test/", nil).Code,
			"status":    gate.serve(http.MethodGet, "https://status.other.test/", nil).Code,
			"rule":      gate.serve(http.MethodGet, "https://rule.other.test/", nil).Code,
			"pin":       gate.serve(http.MethodGet, "https://pin.other.test/", nil, pin).Code,
			"shared":    gate.serve(http.MethodGet, "https://shared.other.test/", nil, link).Code,
			"preflight": gate.serve(http.MethodOptions, "https://public.other.test/", preflight).Code,
		}
		for name, status := range want {
			if got[name] != status {
				t.Errorf("%s, %s: got %d, want %d", when, name, got[name], status)
			}
		}
	}
	open := map[string]int{"public": 200, "status": 200, "rule": 200, "pin": 200, "shared": 200, "preflight": 200}
	check("before", open)
	turn(t, lock, true)
	check("during", map[string]int{"public": 401, "status": 200, "rule": 401, "pin": 401, "shared": 401, "preflight": 401})

	_, landing := gate.signIn(t, "lena@example.com", "public.other.test", "https://public.other.test/")
	if rec := gate.serve(http.MethodGet, "https://public.other.test/", nil, hostCookie(t, landing)); rec.Code != http.StatusOK {
		t.Errorf("with an account: got %d", rec.Code)
	}
	turn(t, lock, false)
	check("after", open)
}

func TestLockdownStopsSharedLinks(t *testing.T) {
	config := protectedRoute(echo(t))
	lock := newSwitch(t)
	gate := newGate(t, ManagerOptions{Lockdown: lock}, config)
	link, err := gate.auth.IssueMagicLink(context.Background(), config.ServiceID, time.Hour, auth.RequestMetadata{}, "")
	if err != nil {
		t.Fatal(err)
	}
	address := "https://wiki.other.test/_portlyn/magic/" + link.Token
	turn(t, lock, true)
	if rec := gate.serve(http.MethodPost, address, nil); rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 {
		t.Fatalf("got %d with %d cookies", rec.Code, len(rec.Result().Cookies()))
	}
	turn(t, lock, false)
	if rec := gate.serve(http.MethodPost, address, nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("the link did not survive the lockdown, got %d", rec.Code)
	}
}

func TestLockdownCutsRunningDownloadsOfStrangers(t *testing.T) {
	stopped := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "first part")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(stopped)
	}))
	defer upstream.Close()
	config := protectedRoute(upstream.URL)
	config.EffectivePolicy.AccessMode = domain.AccessModePublic
	lock := newSwitch(t)
	gate := newGate(t, ManagerOptions{Lockdown: lock}, config)
	front := httptest.NewServer(gate.manager.Handler())
	defer front.Close()

	address, _ := url.Parse(front.URL)
	req := &http.Request{Method: http.MethodGet, URL: address, Host: "wiki.other.test"}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	turn(t, lock, true)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the download goes on")
	}
}
