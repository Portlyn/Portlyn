package proxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

type switchable struct {
	*httptest.Server
	address string
}

func app(t *testing.T, answer string) *switchable {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, answer+string(body))
	}))
	t.Cleanup(server.Close)
	return &switchable{server, server.Listener.Addr().String()}
}

func (s *switchable) restart(t *testing.T, answer string) {
	t.Helper()
	listener, err := net.Listen("tcp", s.address)
	if err != nil {
		t.Skip(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, answer) })}
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(func() { _ = server.Close() })
}

func routeTo(targets ...domain.ServiceTarget) routing.RouteConfig {
	route := publicRoute(1, "app.example.com", "/", targets[0].URL)
	for i := range targets {
		targets[i].ID, targets[i].ServiceID = uint(i+1), 1
	}
	route.Service.NodeID, route.Service.Node = targets[0].NodeID, targets[0].Node
	route.Service.Targets = targets
	return route
}

func request(m *Manager, method, body string, change func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://app.example.com/", strings.NewReader(body))
	req.RemoteAddr = "203.0.113.5:12345"
	if change != nil {
		change(req)
	}
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, req)
	return rec
}

func TestTheNextTargetTakesOverAndHandsBack(t *testing.T) {
	first, second := app(t, "first "), app(t, "second ")
	m := newRuntimeManager(routeTo(domain.ServiceTarget{URL: first.URL}, domain.ServiceTarget{URL: second.URL}))
	expect := func(method, body, want string) {
		t.Helper()
		if rec := request(m, method, body, nil); rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Fatalf("%s answered %d %q, want %q", method, rec.Code, rec.Body.String(), want)
		}
	}
	expect(http.MethodGet, "", "first ")
	first.Close()
	// A form on a connection that is just closing may have arrived already.
	m.transport.CloseIdleConnections()
	expect(http.MethodPost, "order", "second order")
	expect(http.MethodGet, "", "second ")

	first.restart(t, "first again")
	expect(http.MethodGet, "", "second ")
	m.SetTargetChecks(map[uint]TargetCheck{1: {OK: true, CheckedAt: time.Now()}})
	expect(http.MethodGet, "", "first again")
	m.SetTargetChecks(map[uint]TargetCheck{1: {OK: false, CheckedAt: time.Now()}})
	expect(http.MethodGet, "", "second ")
}

func TestAChangedTargetGetsANewChance(t *testing.T) {
	book, now := newTargetBook(), time.Now()
	book.failed(1, now.Add(-time.Second))
	before, after := now.Add(-time.Minute), now
	if book.rank(1, &before, now) != 2 || book.rank(1, &after, now) != 0 || book.rank(1, &before, now.Add(failureHolds)) != 0 {
		t.Fatal("a failure must count until the service changes or it is too old")
	}
}

func TestAPostIsNotSentTwice(t *testing.T) {
	node := uint(7)
	var received atomic.Int32
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Add(1)
		_, _ = io.ReadAll(r.Body)
		conn, _, _ := w.(http.Hijacker).Hijack()
		_ = conn.Close()
	}))
	defer broken.Close()
	other := app(t, "other ")
	behind := domain.ServiceTarget{URL: "http://127.0.0.1:80", NodeID: &node, Node: &domain.Node{ID: node, WGTunnelIP: "10.42.0.3"}, TunnelPort: 20001}
	route := routeTo(behind, domain.ServiceTarget{URL: other.URL})
	manager := func() *Manager {
		tunnel := fakeNodeTunnel{"10.42.0.3:20001": broken.Listener.Addr().String()}
		return NewManager(newFakeRoutingStore(route), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{TunnelDialer: tunnel})
	}
	if rec := request(manager(), http.MethodPost, "pay", nil); rec.Code != http.StatusBadGateway || received.Load() != 1 {
		t.Fatalf("got %d after %d deliveries", rec.Code, received.Load())
	}
	if rec := request(manager(), http.MethodGet, "", nil); rec.Body.String() != "other " {
		t.Fatalf("a safe request must move on: %d %q", rec.Code, rec.Body.String())
	}
}

func TestATargetWithoutItsNodeIsNeverAskedDirectly(t *testing.T) {
	node := uint(7)
	local := app(t, "something on the hub")
	lost := domain.ServiceTarget{URL: local.URL, NodeID: &node}
	m := newRuntimeManager(routeTo(lost))
	if rec := request(m, http.MethodGet, "", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	other := app(t, "other ")
	m = newRuntimeManager(routeTo(lost, domain.ServiceTarget{URL: other.URL}))
	if rec := request(m, http.MethodGet, "", nil); rec.Body.String() != "other " {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestAHangingConnectionMovesOn(t *testing.T) {
	hold := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-hold }))
	defer silent.Close()
	defer close(hold)
	other := app(t, "other ")
	m := newRuntimeManager(routeTo(domain.ServiceTarget{URL: silent.URL}, domain.ServiceTarget{URL: other.URL}))
	time.AfterFunc(quickDialTimeout/2, func() { _ = silent.Listener.Close() })
	started := time.Now()
	if rec := request(m, http.MethodGet, "", nil); rec.Body.String() != "other " || time.Since(started) > 3*quickDialTimeout {
		t.Fatalf("got %d %q after %s", rec.Code, rec.Body.String(), time.Since(started))
	}
}

func TestSpreadVisitorsStayOnTheirTarget(t *testing.T) {
	first, second := app(t, "first "), app(t, "second ")
	route := routeTo(domain.ServiceTarget{URL: first.URL}, domain.ServiceTarget{URL: second.URL})
	route.Service.SpreadTargets = true
	m := newRuntimeManager(route)
	seen := map[string]*http.Cookie{}
	for range 4 {
		rec := request(m, http.MethodGet, "", nil)
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 || !cookies[0].HttpOnly {
			t.Fatalf("cookies %v", cookies)
		}
		seen[rec.Body.String()] = cookies[0]
	}
	if len(seen) != 2 {
		t.Fatalf("everybody went to %v", seen)
	}
	with := func(cookie *http.Cookie) func(*http.Request) {
		return func(r *http.Request) { r.AddCookie(cookie) }
	}
	for answer, cookie := range seen {
		for range 3 {
			if rec := request(m, http.MethodGet, "", with(cookie)); rec.Body.String() != answer || len(rec.Result().Cookies()) != 0 {
				t.Fatalf("moved from %q to %q", answer, rec.Body.String())
			}
		}
	}
	second.Close()
	rec := request(m, http.MethodGet, "", with(seen["second "]))
	if rec.Body.String() != "first " || rec.Result().Cookies()[0].Value != seen["first "].Value {
		t.Fatalf("%q %v", rec.Body.String(), rec.Result().Cookies())
	}
}

func TestTheTargetCookieStaysHere(t *testing.T) {
	headers := http.Header{"Cookie": {"portlyn_target_1=2; theme=dark"}}
	stripPortlynCookies(headers)
	if got := headers.Get("Cookie"); got != "theme=dark" {
		t.Fatalf("the app got %q", got)
	}
}

func closedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return "http://" + listener.Addr().String()
}

func sleepingManager(t *testing.T, accessMode string) (*Manager, chan uint) {
	t.Helper()
	route := routeTo(domain.ServiceTarget{URL: closedAddress(t), MAC: "00:11:22:33:44:55"})
	route.EffectivePolicy.AccessMode = accessMode
	m := newRuntimeManager(route)
	packets := make(chan uint, 10)
	m.SetWaker(func(_ context.Context, _ domain.Service, target domain.ServiceTarget) error {
		packets <- target.ID
		return nil
	})
	return m, packets
}

func browser(r *http.Request) { r.Header.Set("Accept", "text/html") }

func TestVisitorsWaitForASleepingMachine(t *testing.T) {
	m, packets := sleepingManager(t, domain.AccessModePublic)
	rec := request(m, http.MethodGet, "", browser)
	if body := rec.Body.String(); rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" ||
		!strings.Contains(body, `http-equiv="refresh" content="5"`) || !strings.Contains(body, "Waking up svc") {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), body)
	}
	select {
	case id := <-packets:
		if id != 1 {
			t.Fatalf("woke %d", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no packet")
	}
	rec = request(m, http.MethodGet, "", nil)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") != "5" || !strings.Contains(rec.Body.String(), "target_waking") {
		t.Fatalf("%d %v %s", rec.Code, rec.Header(), rec.Body.String())
	}
	select {
	case <-packets:
		t.Fatal("two packets within a minute")
	case <-time.After(100 * time.Millisecond):
	}
	if rec = request(m, http.MethodPost, "x", browser); strings.Contains(rec.Body.String(), "refresh") {
		t.Fatal("a form must not be repeated as a different request")
	}
}

func TestWaitingEnds(t *testing.T) {
	m, _ := sleepingManager(t, domain.AccessModePublic)
	request(m, http.MethodGet, "", browser)
	wait := m.wakes.waits[1]
	wait.started = wait.started.Add(-wakeLimit)
	rec := request(m, http.MethodGet, "", browser)
	if body := rec.Body.String(); strings.Contains(body, "refresh") || !strings.Contains(body, "did not wake up") {
		t.Fatal(body)
	}
	wait.visited = wait.visited.Add(-wakeForgotten)
	if rec = request(m, http.MethodGet, "", browser); !strings.Contains(rec.Body.String(), "Waking up") {
		t.Fatal("trying again later must start over")
	}
}

func TestNobodyWakesAMachineWithoutBeingLetIn(t *testing.T) {
	m, packets := sleepingManager(t, domain.AccessModeAuthenticated)
	rec := request(m, http.MethodOptions, "", func(r *http.Request) {
		r.Body, r.ContentLength = http.NoBody, 0
		r.Header.Set("Origin", "https://elsewhere.example")
		r.Header.Set("Access-Control-Request-Method", "GET")
	})
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("got %d", rec.Code)
	}
	blocked := routeTo(domain.ServiceTarget{URL: closedAddress(t), MAC: "00:11:22:33:44:55"})
	blocked.BlockCIDRs = []string{"203.0.113.0/24"}
	refusing := newRuntimeManager(blocked)
	refusing.SetWaker(m.wakes.waker)
	if rec := request(refusing, http.MethodGet, "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("got %d", rec.Code)
	}
	select {
	case <-packets:
		t.Fatal("a refused visitor woke the machine")
	case <-time.After(100 * time.Millisecond):
	}
}
