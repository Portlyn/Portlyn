package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
	"portlyn/internal/store"
)

// running tells for each request whether it was cut or went on to its end.
type running struct {
	gate    *gate
	arrived chan struct{}
	finish  chan struct{}
	result  chan bool
}

func newRunning(t *testing.T, options ManagerOptions, change func(*routing.RouteConfig)) *running {
	t.Helper()
	out := &running{arrived: make(chan struct{}), finish: make(chan struct{}), result: make(chan bool, 1)}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		out.arrived <- struct{}{}
		select {
		case <-r.Context().Done():
			out.result <- true
		case <-out.finish:
			out.result <- false
		}
	}))
	t.Cleanup(upstream.Close)
	route := protectedRoute(upstream.URL)
	change(&route)
	out.gate = newKeyGate(t, options, route)
	return out
}

func (r *running) cut(t *testing.T, request, change func()) bool {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); request() }()
	defer func() { <-done }()
	<-r.arrived
	watch := changeWatch{checked: time.Now()}
	changes := store.NewChangeStore(r.gate.db)
	r.gate.manager.changes = changes
	var err error
	if watch.stamp, err = changes.Stamp(t.Context()); err != nil {
		t.Error(err)
	}
	change()
	r.gate.manager.followChanges(t.Context(), &watch)
	select {
	case ended := <-r.result:
		return ended
	case <-time.After(100 * time.Millisecond):
		r.finish <- struct{}{}
		return <-r.result
	}
}

func TestARunningRequestEndsWithTheAccess(t *testing.T) {
	const device, revoked = deviceCert, "revoked"
	type fixture struct {
		*running
		t     *testing.T
		lena  *domain.User
		key   *domain.ServiceKey
		certs fakeCerts
	}
	settings := func(change func(*routing.RouteConfig)) func(*fixture) {
		return func(f *fixture) {
			routes := f.gate.manager.routes.(*fakeRoutingStore)
			route, err := routes.GetRouteByID(t.Context(), "3")
			if err != nil {
				f.t.Fatal(err)
			}
			change(route)
			f.gate.manager.routes = newFakeRoutingStore(*route)
			// The other hub writes the service, this one only sees that.
			if err := f.gate.db.Create(&domain.ServiceGroup{Name: "saved"}).Error; err != nil {
				f.t.Fatal(err)
			}
		}
	}
	nothing := func(*fixture) {}
	account := func(f *fixture) func() {
		_, landing := f.gate.signIn(f.t, "lena@example.com", "wiki.other.test", wiki+"/")
		return func() { f.gate.serve(http.MethodGet, wiki+"/", nil, hostCookie(f.t, landing)) }
	}
	key := func(f *fixture) func() {
		value, item := f.gate.addKey(f.t, domain.ServiceKey{Name: "Phone"})
		f.key = item
		return func() { f.gate.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {value}}) }
	}
	certificate := func(f *fixture) func() {
		return func() { f.gate.serveWithCert(device, http.MethodGet, wiki+"/", nil) }
	}
	named := func(route *routing.RouteConfig) {
		route.EffectivePolicy.AccessMode, route.EffectivePolicy.AllowedUsers = domain.AccessModeRestricted, []uint{1}
	}
	public := func(route *routing.RouteConfig) { route.EffectivePolicy.AccessMode = domain.AccessModePublic }
	guest := func(f *fixture) func() { return func() { f.gate.serve(http.MethodGet, wiki+"/", nil) } }
	byCertificate := func(route *routing.RouteConfig) { route.EffectiveMethod = domain.AccessMethodClientCert }

	for name, tc := range map[string]struct {
		route  func(*routing.RouteConfig)
		way    func(*fixture) func()
		change func(*fixture)
		cut    bool
	}{
		"nothing":         {named, account, nothing, false},
		"another setting": {named, account, settings(func(route *routing.RouteConfig) { route.AccessMessage = "Hi" }), false},
		"person removed":  {named, account, settings(func(route *routing.RouteConfig) { route.EffectivePolicy.AllowedUsers = []uint{9} }), true},
		"account closed": {named, account, func(f *fixture) {
			_ = f.gate.users.UpdateColumns(context.Background(), 1, map[string]any{"active": false})
		}, true},
		"now public":      {named, account, settings(public), false},
		"paused":          {public, guest, settings(func(route *routing.RouteConfig) { route.Paused = true }), true},
		"address blocked": {public, guest, settings(func(route *routing.RouteConfig) { route.BlockCIDRs = []string{"203.0.113.0/24"} }), true},
		"rule refuses": {public, guest, settings(func(route *routing.RouteConfig) {
			route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Paths: []string{"/"}}}
		}), true},
		"rule refuses something else": {public, guest, settings(func(route *routing.RouteConfig) {
			route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Paths: []string{"/admin"}}}
		}), false},
		"now with a sign-in":  {public, guest, settings(func(route *routing.RouteConfig) { route.EffectivePolicy.AccessMode = domain.AccessModeAuthenticated }), true},
		"key goes on":         {named, key, settings(func(route *routing.RouteConfig) { route.AccessMessage = "Hi" }), false},
		"key gone":            {named, key, func(f *fixture) { _ = f.gate.db.Delete(f.key).Error }, true},
		"certificate goes on": {byCertificate, certificate, settings(func(route *routing.RouteConfig) { route.AccessMessage = "Hi" }), false},
		"certificate revoked": {byCertificate, certificate, func(f *fixture) {
			f.certs[device] = clientcert.Result{Certificate: &domain.ClientCertificate{Name: "tablet"}, Reason: revoked}
			settings(func(*routing.RouteConfig) {})(f)
		}, true},
		"service gone": {public, guest, func(f *fixture) {
			f.gate.manager.routes = newFakeRoutingStore()
			_ = f.gate.db.Create(&domain.ServiceGroup{Name: "saved"}).Error
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fixture{t: t, running: newRunning(t, ManagerOptions{}, tc.route), certs: fakeCerts{device: {Certificate: &domain.ClientCertificate{Name: "tablet"}}}}
			f.gate.manager.SetClientCertificates(f.certs)
			if cut := f.cut(t, tc.way(f), func() { tc.change(f) }); cut != tc.cut {
				t.Fatalf("cut is %t", cut)
			}
		})
	}
}

func TestADeviceGivenAwayEndsWhatItHasOpen(t *testing.T) {
	r := newRunning(t, ManagerOptions{}, func(*routing.RouteConfig) {})
	r.gate.signIn(t, "lena@example.com", "wiki.other.test", "/")
	r.gate.signIn(t, "tom@example.com", "wiki.other.test", "/")
	lena, tom := uint(1), uint(2)
	of := &laptop{&domain.Client{ID: 1, Name: "Laptop", UserID: &lena}}
	request := func() { r.gate.serveFrom(of, httptest.NewRequest(http.MethodGet, wiki+"/", nil)) }
	saved := func() { _ = r.gate.db.Create(&domain.Group{Name: "saved"}).Error }
	if r.cut(t, request, func() {}) {
		t.Error("cut without a reason")
	}
	if !r.cut(t, request, func() { of.device = &domain.Client{ID: 1, Name: "Laptop", UserID: &tom}; saved() }) {
		t.Error("the app still takes it for the one before")
	}
}

func TestAChangeOnAnotherHubIsServedAtOnce(t *testing.T) {
	g := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	changes := store.NewChangeStore(g.db)
	g.manager.changes = changes
	watch := changeWatch{checked: time.Now()}
	follow := func() { g.manager.followChanges(t.Context(), &watch) }
	follow()
	follow()
	if rec := g.serve(http.MethodGet, wiki+"/", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("before: %d", rec.Code)
	}
	route := protectedRoute(echo(t))
	route.EffectivePolicy.AccessMode = domain.AccessModePublic
	other := testRouteConfig("4", "new.other.test", "/")
	g.manager.routes = newFakeRoutingStore(route, other)
	calls := func() int { return g.manager.routes.(*fakeRoutingStore).Calls() }
	follow()
	g.serve(http.MethodGet, wiki+"/", nil)
	if calls() != 0 {
		t.Error("read again although nothing was saved")
	}
	if err := g.db.Create(&domain.Group{Name: "saved"}).Error; err != nil {
		t.Fatal(err)
	}
	heard := 0
	g.manager.OnChange(func(context.Context) { heard++ })
	follow()
	if rec := g.serve(http.MethodGet, wiki+"/", nil); rec.Code != http.StatusOK || heard != 1 {
		t.Fatalf("after: %d, heard %d", rec.Code, heard)
	}
}
