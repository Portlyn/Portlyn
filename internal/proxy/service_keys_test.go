package proxy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
	"portlyn/internal/store"
)

// mirror answers with everything the app gets to see.
func mirror(t *testing.T) string {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"uri": r.URL.RequestURI(), "header": r.Header})
	}))
	t.Cleanup(upstream.Close)
	return upstream.URL
}

func newKeyGate(t *testing.T, options ManagerOptions, routes ...routing.RouteConfig) *gate {
	t.Helper()
	g := newGate(t, options, routes...)
	g.auth.SetServiceKeyStore(store.NewServiceKeyStore(g.db))
	return g
}

func (g *gate) addKey(t *testing.T, item domain.ServiceKey) (string, *domain.ServiceKey) {
	t.Helper()
	prefix, key, hash, err := auth.GenerateServiceKey()
	if err != nil {
		t.Fatal(err)
	}
	item.Prefix, item.KeyHash = prefix, hash
	if item.ServiceID == 0 {
		item.ServiceID = 3
	}
	if err := store.NewServiceKeyStore(g.db).Create(context.Background(), &item); err != nil {
		t.Fatal(err)
	}
	return key, &item
}

func basic(user, password string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
}

func errorCode(rec *httptest.ResponseRecorder) string {
	var body struct {
		Error struct{ Code string }
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return body.Error.Code
}

const wiki = "https://wiki.other.test"

func TestAKeyOpensItsServiceAndStaysHere(t *testing.T) {
	restricted := protectedRoute(mirror(t))
	restricted.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted}
	pin := restricted
	pin.EffectiveMethod = domain.AccessMethodPIN
	sso := restricted
	sso.EffectiveMethod = domain.AccessMethodOIDCOnly

	for name, route := range map[string]routing.RouteConfig{"restricted": restricted, "pin": pin, "single sign-on": sso} {
		t.Run(name, func(t *testing.T) {
			gate := newKeyGate(t, ManagerOptions{}, route)
			key, _ := gate.addKey(t, domain.ServiceKey{Name: "Phone", InAddress: true})
			for way, request := range map[string]struct {
				query  string
				header http.Header
			}{
				"bearer":              {header: http.Header{"Authorization": {"Bearer " + key}}},
				"own header":          {header: http.Header{"X-Portlyn-Key": {key}}},
				"basic auth":          {header: http.Header{"Authorization": {basic("anybody", key)}}},
				"basic auth, no user": {header: http.Header{"Authorization": {basic("", key)}}},
				"address":             {query: "&portlyn_key=" + key},
			} {
				rec := gate.serve(http.MethodPost, wiki+"/api?b=2&a=1"+request.query+"&c=%2F", request.header)
				if rec.Code != http.StatusOK {
					t.Fatalf("%s: %d %s", way, rec.Code, rec.Body)
				}
				if strings.Contains(rec.Body.String(), key) || strings.Contains(rec.Body.String(), "Authorization") || !strings.Contains(rec.Body.String(), `"/api?b=2\u0026a=1\u0026c=%2F"`) {
					t.Fatalf("%s: the app got %s", way, rec.Body)
				}
			}
		})
	}
}

func TestTheAppKeepsItsOwnAuthorization(t *testing.T) {
	public := protectedRoute(mirror(t))
	public.Host, public.EffectivePolicy.AccessMode = "open.other.test", domain.AccessModePublic
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(public.TargetURL), public)
	key, _ := gate.addKey(t, domain.ServiceKey{Name: "Phone"})
	for _, own := range []string{"Bearer token-of-the-app", basic("lena", "secret"), "MediaBrowser Token=x"} {
		rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"Authorization": {own}, "X-Portlyn-Key": {key}})
		var got struct{ Header http.Header }
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Header.Get("Authorization") != own || got.Header.Get("X-Portlyn-Key") != "" {
			t.Fatalf("%q arrived as %v (%d)", own, got.Header, rec.Code)
		}
		if rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"Authorization": {own}}); rec.Code != http.StatusUnauthorized {
			t.Fatalf("%q opened the service: %d", own, rec.Code)
		}
	}
	// Where nobody has to sign in, keys are not looked at, but do not leak either.
	for _, value := range []string{key, "plyk_00000000_old"} {
		rec := gate.serve(http.MethodGet, "https://open.other.test/?portlyn_key="+value, http.Header{"Authorization": {"Bearer " + value}, "Referer": {wiki + "/?portlyn_key=" + value}})
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "plyk_") {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
}

func TestKeysThatDoNotOpen(t *testing.T) {
	other := protectedRoute(echo(t))
	other.ID, other.ServiceID, other.Service.ID, other.Host = "4", 4, 4, "photos.other.test"
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(other.TargetURL), other)
	past := time.Now().UTC().Add(-time.Minute)
	valid, item := gate.addKey(t, domain.ServiceKey{Name: "Phone"})
	expired, _ := gate.addKey(t, domain.ServiceKey{Name: "Old", ExpiresAt: &past})
	foreign, _ := gate.addKey(t, domain.ServiceKey{Name: "Photos", ServiceID: 4})

	for name, tc := range map[string]struct {
		key    string
		status int
		code   string
	}{
		"expired":       {expired, 401, "expired_key"},
		"other service": {foreign, 401, "invalid_key"},
		"wrong secret":  {valid + "x", 401, "invalid_key"},
		"made up":       {"plyk_deadbeef_nothing", 401, "invalid_key"},
		"no key at all": {"hello", 401, "invalid_key"},
	} {
		if rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {tc.key}}); rec.Code != tc.status || errorCode(rec) != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {valid}}); rec.Code != http.StatusOK {
		t.Fatalf("the right key: %d", rec.Code)
	}
	if _, err := store.NewServiceKeyStore(gate.db).Delete(context.Background(), 3, item.ID); err != nil {
		t.Fatal(err)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {valid}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a revoked key still works: %d", rec.Code)
	}
}

func TestAKeyInTheAddressBecomesACookie(t *testing.T) {
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(mirror(t)))
	key, item := gate.addKey(t, domain.ServiceKey{Name: "Kiosk", InAddress: true, Paths: domain.JSONStringSlice{"/board"}})
	headerOnly, _ := gate.addKey(t, domain.ServiceKey{Name: "Script"})

	rec := gate.serve(http.MethodGet, wiki+"/board//a%2Fb?x=1&portlyn_key="+key, asBrowser)
	if got := rec.Header().Get("Location"); rec.Code != http.StatusFound || got != "/board//a%2Fb?x=1" || rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("%d to %q", rec.Code, got)
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" {
		t.Fatalf("unsafe cookie: %+v", cookie)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/board", asBrowser, cookie); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "plyk_") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/admin", asBrowser, cookie); rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/route-login") {
		t.Fatalf("outside of its paths the cookie has to lead to the sign-in: %d", rec.Code)
	}

	for name, value := range map[string]string{"not allowed in the address": headerOnly, "wrong": "plyk_deadbeef_nothing"} {
		rec := gate.serve(http.MethodGet, wiki+"/board?portlyn_key="+value, asBrowser)
		location, _ := url.Parse(rec.Header().Get("Location"))
		if rec.Code != http.StatusFound || location.Host != "portlyn.example.com" || strings.Contains(rec.Header().Get("Location"), "plyk_") || len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s: %d to %q", name, rec.Code, location)
		}
	}
	if rec := gate.serve(http.MethodGet, wiki+"/board?portlyn_key="+headerOnly, nil); rec.Code != http.StatusForbidden || errorCode(rec) != "key_in_address" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}

	if _, err := store.NewServiceKeyStore(gate.db).Delete(context.Background(), 3, item.ID); err != nil {
		t.Fatal(err)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/board", asBrowser, cookie); rec.Code != http.StatusFound {
		t.Fatalf("the cookie outlives the key: %d", rec.Code)
	}
}

func TestAKeyKeepsToItsPathsAndMethods(t *testing.T) {
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	reader, _ := gate.addKey(t, domain.ServiceKey{Name: "Reader", Paths: domain.JSONStringSlice{"/api/*/items", "/feed/$"}, Methods: domain.JSONStringSlice{"GET", "HEAD"}})
	// The API refuses empty paths. One that got in anyway must not mean every path.
	nowhere, _ := gate.addKey(t, domain.ServiceKey{Name: "Nowhere", Paths: domain.JSONStringSlice{" "}})

	for request, want := range map[string]int{
		"GET /api/v1/items":            200,
		"GET /api/v1/items/7":          200,
		"HEAD /api/v1/items":           200,
		"GET /feed":                    200,
		"GET /feed/private":            403,
		"POST /api/v1/items":           403,
		"GET /api/v1":                  403,
		"GET /API/v1/items":            403,
		"GET /api/v1;x/items/../users": 400,
		"GET /admin;/api/v1/items":     403,
		"GET /":                        403,
	} {
		method, path, _ := strings.Cut(request, " ")
		if rec := gate.serve(method, wiki+path, http.Header{"X-Portlyn-Key": {reader}}); rec.Code != want {
			t.Errorf("%s: %d", request, rec.Code)
		}
	}
	for name, value := range map[string]string{"X-HTTP-Method-Override": "DELETE", "X_Http_Method": "put", "Upgrade": "websocket"} {
		if rec := gate.serve(http.MethodGet, wiki+"/feed", http.Header{"X-Portlyn-Key": {reader}, name: {value}}); rec.Code != http.StatusForbidden || errorCode(rec) != "key_scope" {
			t.Errorf("%s got through with a key for reading: %d", name, rec.Code)
		}
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {nowhere}}); rec.Code != http.StatusForbidden {
		t.Errorf("a blank path opened everything: %d", rec.Code)
	}
}

func TestOtherLimitsHoldForKeys(t *testing.T) {
	target := echo(t)
	now := time.Now().UTC()
	closed := domain.AccessWindow{StartTime: now.Add(2 * time.Hour).Format("15:04"), EndTime: now.Add(3 * time.Hour).Format("15:04")}
	for name, tc := range map[string]struct {
		change func(*routing.RouteConfig)
		reason string
	}{
		"network": {func(r *routing.RouteConfig) { r.BlockCIDRs = []string{"203.0.113.0/24"} }, "blocked_network"},
		"hours":   {func(r *routing.RouteConfig) { r.AccessWindows = []domain.AccessWindow{closed} }, "access_window"},
		"rule": {func(r *routing.RouteConfig) {
			r.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Paths: []string{"/"}}}
		}, "access_rule_deny"},
	} {
		route := protectedRoute(target)
		tc.change(&route)
		recorder, err := accesslog.New(accesslog.Options{Capacity: 5})
		if err != nil {
			t.Fatal(err)
		}
		gate := newKeyGate(t, ManagerOptions{AccessLog: recorder}, route)
		key, _ := gate.addKey(t, domain.ServiceKey{Name: "Phone"})
		rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {key}})
		if entry := recorder.List(accesslog.Filter{}, 1)[0]; rec.Code != http.StatusForbidden || entry.Reason != tc.reason {
			t.Errorf("%s: %d %+v", name, rec.Code, entry)
		}
	}
}

func TestUsesOfAKeyAreRecorded(t *testing.T) {
	recorder, err := accesslog.New(accesslog.Options{Capacity: 5})
	if err != nil {
		t.Fatal(err)
	}
	gate := newKeyGate(t, ManagerOptions{AccessLog: recorder}, protectedRoute(echo(t)))
	key, item := gate.addKey(t, domain.ServiceKey{Name: "Phone of Lena"})
	gate.serve(http.MethodGet, wiki+"/a", http.Header{"X-Portlyn-Key": {key}})
	gate.serve(http.MethodGet, wiki+"/b", http.Header{"X-Portlyn-Key": {key + "x"}})
	entries := recorder.List(accesslog.Filter{}, 5)
	if entries[1].KeyName != "Phone of Lena" || entries[1].Outcome != "proxied" || entries[0].KeyName != "" || entries[0].Reason != "invalid_key" {
		t.Fatalf("%+v", entries)
	}
	if found := recorder.List(accesslog.Filter{Query: "lena"}, 5); len(found) != 1 {
		t.Fatalf("the name of the key finds %d entries", len(found))
	}
	used, err := store.NewServiceKeyStore(gate.db).FindByPrefix(context.Background(), item.Prefix)
	if err != nil || used.LastUsedAt == nil || time.Since(*used.LastUsedAt) > time.Minute {
		t.Fatalf("last use: %+v %v", used, err)
	}
}

func TestWrongKeysAreLimitedPerAddress(t *testing.T) {
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	key, item := gate.addKey(t, domain.ServiceKey{Name: "Phone"})
	try := func(address, value string) string {
		req := httptest.NewRequest(http.MethodGet, wiki+"/", nil)
		req.RemoteAddr = address + ":4000"
		req.Header.Set("X-Portlyn-Key", value)
		rec := httptest.NewRecorder()
		gate.manager.Handler().ServeHTTP(rec, req)
		return errorCode(rec)
	}
	guess := item.Prefix + "_guess"
	for range 100 {
		if got := try("203.0.113.5", guess); got != "invalid_key" {
			t.Fatal(got)
		}
	}
	if got := try("203.0.113.5", guess); got != "too_many_wrong_keys" {
		t.Fatalf("guessing goes on: %q", got)
	}
	if got := try("203.0.113.5", key); got != "too_many_wrong_keys" {
		t.Fatalf("the right guess still counts: %q", got)
	}
	if got := try("203.0.113.6", key); got != "" {
		t.Fatalf("another address is locked out too: %q", got)
	}
	// Somebody else at home with another key is not locked out by one old phone.
	other, _ := gate.addKey(t, domain.ServiceKey{Name: "Tablet"})
	for range 300 {
		if got := try("203.0.113.5", other); got != "" {
			t.Fatalf("right keys are counted: %q", got)
		}
	}
}

func TestOnlyProgramsAreAskedForAPassword(t *testing.T) {
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	if got := gate.serve(http.MethodGet, wiki+"/", nil).Header().Get("WWW-Authenticate"); got == "" {
		t.Error("a program does not learn that it can send a password")
	}
	for name, value := range map[string]string{"Sec-Fetch-Mode": "cors", "User-Agent": "Mozilla/5.0 (X11; Linux x86_64)"} {
		if got := gate.serve(http.MethodGet, wiki+"/", http.Header{name: {value}}).Header().Get("WWW-Authenticate"); got != "" {
			t.Errorf("a browser known by %s asks for a password in the middle of a page", name)
		}
	}
}

// slowKeys counts the writes and can fail like a database that does not answer.
type slowKeys struct {
	*store.ServiceKeyStore
	writes atomic.Int32
	down   atomic.Bool
}

func (s *slowKeys) FindByPrefix(ctx context.Context, prefix string) (*domain.ServiceKey, error) {
	if s.down.Load() {
		return nil, errors.New("database is locked")
	}
	return s.ServiceKeyStore.FindByPrefix(ctx, prefix)
}

func (s *slowKeys) TouchLastUsed(ctx context.Context, id uint, at time.Time) error {
	s.writes.Add(1)
	time.Sleep(50 * time.Millisecond)
	return s.ServiceKeyStore.TouchLastUsed(ctx, id, at)
}

func TestManyRequestsWriteTheLastUseOnce(t *testing.T) {
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	key, _ := gate.addKey(t, domain.ServiceKey{Name: "Phone"})
	keys := &slowKeys{ServiceKeyStore: store.NewServiceKeyStore(gate.db)}
	gate.auth.SetServiceKeyStore(keys)
	var all sync.WaitGroup
	for range 40 {
		all.Go(func() {
			if rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {key}}); rec.Code != http.StatusOK {
				t.Errorf("%d %s", rec.Code, rec.Body)
			}
		})
	}
	all.Wait()
	if got := keys.writes.Load(); got != 1 {
		t.Fatalf("%d writes for requests at the same time", got)
	}
}

func TestAKeyThatCannotBeCheckedIsNotCalledWrong(t *testing.T) {
	gate := newKeyGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	key, _ := gate.addKey(t, domain.ServiceKey{Name: "Phone"})
	keys := &slowKeys{ServiceKeyStore: store.NewServiceKeyStore(gate.db)}
	keys.down.Store(true)
	gate.auth.SetServiceKeyStore(keys)
	if rec := gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {key}}); rec.Code != http.StatusServiceUnavailable || errorCode(rec) != "key_unchecked" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
