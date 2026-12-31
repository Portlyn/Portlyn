package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

func publicRoute(id uint, host, path, target string) routing.RouteConfig {
	return routing.RouteConfig{
		ID: string(rune('0' + id)), ServiceID: id, ServiceName: "svc", Host: host, Path: path, TargetURL: target,
		Service:         domain.Service{ID: id, Name: "svc", Path: path, TargetURL: target},
		EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic},
	}
}

func newRuntimeManager(routes ...routing.RouteConfig) *Manager {
	store := newFakeRoutingStore(routes...)
	return NewManager(store, NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{LocalCacheTTL: time.Hour, LocalCacheCapacity: 16})
}

func ask(m *Manager, method, target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	req.RemoteAddr = "203.0.113.5:12345"
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, req)
	return rec
}

func TestErrorsOfTheAppDoNotCloseTheService(t *testing.T) {
	status, calls := http.StatusBadGateway, 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(status)
	}))
	defer upstream.Close()
	m := newRuntimeManager(publicRoute(1, "app.example.com", "/", upstream.URL))
	for range 5 {
		if rec := ask(m, http.MethodGet, "http://app.example.com/broken"); rec.Code != http.StatusBadGateway {
			t.Fatalf("got %d", rec.Code)
		}
	}
	status = http.StatusOK
	if rec := ask(m, http.MethodGet, "http://app.example.com/"); rec.Code != http.StatusOK {
		t.Fatalf("one broken page closed the whole app: %d", rec.Code)
	}
	if calls != 6 {
		t.Fatalf("the app was asked %d times", calls)
	}
}

func TestAnAppIsBackAsSoonAsItListens(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	m := newRuntimeManager(publicRoute(1, "app.example.com", "/", "http://"+address))
	for range 5 {
		if rec := ask(m, http.MethodGet, "http://app.example.com/"); rec.Code != http.StatusBadGateway {
			t.Fatalf("got %d", rec.Code)
		}
	}
	listener, err = net.Listen("tcp", address)
	if err != nil {
		t.Skip(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()
	if rec := ask(m, http.MethodGet, "http://app.example.com/"); rec.Code != http.StatusOK {
		t.Fatalf("still closed after the app came back: %d", rec.Code)
	}
}

type countingTransport struct {
	calls int
	err   error
}

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls++
	return nil, c.err
}

type timeoutError struct{}

func (timeoutError) Error() string { return "i/o timeout" }
func (timeoutError) Timeout() bool { return true }

func TestOnlyRequestsThatNeverArrivedAreRepeated(t *testing.T) {
	refused := &net.OpError{Op: "dial", Err: errors.New("connection refused")}
	slow := &net.OpError{Op: "dial", Err: timeoutError{}}
	cases := map[string]struct {
		method string
		err    error
		calls  int
	}{
		"refused":              {http.MethodGet, refused, 2},
		"refused post":         {http.MethodPost, refused, 1},
		"no answer in time":    {http.MethodGet, errors.New("timeout awaiting response headers"), 1},
		"connection timed out": {http.MethodGet, slow, 1},
	}
	for name, c := range cases {
		base := &countingTransport{err: c.err}
		transport := &retryTransport{base: base, retries: 1, backoff: time.Millisecond}
		req, _ := http.NewRequestWithContext(context.Background(), c.method, "http://app/", nil)
		if _, err := transport.RoundTrip(req); err == nil || base.calls != c.calls {
			t.Errorf("%s: %d calls, want %d", name, base.calls, c.calls)
		}
	}
	if hangs(refused) || !hangs(slow) || hangs(context.Canceled) {
		t.Error("only a connection that times out may open the breaker")
	}
}

func TestATargetThatHangsIsLeftAloneForAWhile(t *testing.T) {
	m := newRuntimeManager()
	for range 3 {
		m.recordTargetFailure("http://10.0.0.1", errors.New("i/o timeout"))
	}
	if degraded, _ := m.isTargetDegraded("http://10.0.0.1"); !degraded {
		t.Fatal("every visitor would wait for the timeout")
	}
}

func TestABrokenServiceDoesNotTakeTheHostDown(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer upstream.Close()
	broken := publicRoute(2, "app.example.com", "/private", upstream.URL)
	broken.AccessWindows = []domain.AccessWindow{{StartTime: "09:00", EndTime: "18:00", Timezone: "Europe/Berln"}}
	good := publicRoute(1, "app.example.com", "/", upstream.URL)
	store := newFakeRoutingStore(good)
	store.routesByHost["app.example.com"] = []routing.RouteConfig{good, broken}
	m := NewManager(store, NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{LocalCacheTTL: time.Hour, LocalCacheCapacity: 16})
	if rec := ask(m, http.MethodGet, "http://app.example.com/"); rec.Code != http.StatusOK {
		t.Fatalf("a typo in one service closed the other: %d", rec.Code)
	}
	if rec := ask(m, http.MethodGet, "http://app.example.com/private/x"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("a broken service must not fall through to another one: %d", rec.Code)
	}
}

func TestEncodedAddressesInThePathSurvive(t *testing.T) {
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.URL.EscapedPath() }))
	defer upstream.Close()
	m := newRuntimeManager(publicRoute(1, "app.example.com", "/", upstream.URL))
	for sent, want := range map[string]string{
		"/x/https%3A%2F%2Fhost": "/x/https%3A%2F%2Fhost",
		"//a//b":                "/a/b",
		"//a/b%2Fc":             "/a/b%2Fc",
		"/plain/path/":          "/plain/path/",
	} {
		ask(m, http.MethodGet, "http://app.example.com"+sent)
		if got != want {
			t.Errorf("%s reached the app as %s, want %s", sent, got, want)
		}
	}
	if rec := ask(m, http.MethodGet, "http://app.example.com/a%2F..%2Fadmin"); rec.Code != http.StatusBadRequest {
		t.Errorf("encoded dot segments passed: %d", rec.Code)
	}
}

func TestSetCanonicalPathKeepsBothFormsInStep(t *testing.T) {
	u := &url.URL{Path: "//x/https://host", RawPath: "//x/https%3A%2F%2Fhost"}
	setCanonicalPath(u, "/x/https:/host")
	if u.Path != "/x/https://host" || u.EscapedPath() != "/x/https%3A%2F%2Fhost" {
		t.Fatalf("%q %q", u.Path, u.EscapedPath())
	}
}

func TestHoursPastMidnightBelongToTheEveningBefore(t *testing.T) {
	windows := []domain.AccessWindow{{DaysOfWeek: []string{"mon"}, StartTime: "22:00", EndTime: "06:00", Timezone: "UTC"}}
	for at, want := range map[string]bool{
		"2027-01-04T05:00:00Z": false,
		"2027-01-04T22:30:00Z": true,
		"2027-01-05T05:00:00Z": true,
		"2027-01-05T06:01:00Z": false,
		"2027-01-05T22:30:00Z": false,
	} {
		moment, _ := time.Parse(time.RFC3339, at)
		if open, err := AccessWindowsOpen(windows, moment); err != nil || open != want {
			t.Errorf("%s: open %t, want %t, %v", at, open, want, err)
		}
	}
	allDay := []domain.AccessWindow{{DaysOfWeek: []string{"sunday"}, StartTime: "00:00", EndTime: "00:00"}}
	moment, _ := time.Parse(time.RFC3339, "2027-01-03T15:00:00Z")
	if open, _ := AccessWindowsOpen(allDay, moment); !open {
		t.Error("the same start and end means the whole day")
	}
	if _, err := AccessWindowsOpen([]domain.AccessWindow{{DaysOfWeek: []string{"mo"}, StartTime: "09:00", EndTime: "18:00"}}, moment); err == nil {
		t.Error("an unknown day must not open the service every day")
	}
}

func TestTransportsAreSharedBetweenRebuilds(t *testing.T) {
	m := newRuntimeManager()
	config := publicRoute(1, "app.example.com", "/", "https://10.0.0.5")
	config.Service.UpstreamSkipVerify = true
	for range 3 {
		if _, err := m.routeFromConfig(config); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.transports) != 1 {
		t.Fatalf("%d connection pools for one service", len(m.transports))
	}
}
