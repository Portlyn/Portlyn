package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"testing"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/auth"
	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/routing"
)

// serveWithCert is serve for a device that shows a certificate.
func (g *gate) serveWithCert(cert byte, method, target string, header http.Header, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := certRequest(cert, method, target)
	for name, values := range header {
		req.Header[name] = values
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	g.manager.Handler().ServeHTTP(rec, req)
	return rec
}

func certRequest(cert byte, method, target string) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	req.RemoteAddr = "203.0.113.5:12345"
	req.TLS = &tls.ConnectionState{ServerName: req.Host}
	if cert != noCert {
		req.TLS.PeerCertificates = []*x509.Certificate{{Raw: []byte{cert}}}
	}
	return req
}

func newWaysGate(t *testing.T, route routing.RouteConfig) *gate {
	t.Helper()
	g := newKeyGate(t, ManagerOptions{}, route)
	g.manager.SetClientCertificates(fakeCerts{
		deviceCert:  {Certificate: &domain.ClientCertificate{Name: "tablet"}},
		revokedCert: {Certificate: &domain.ClientCertificate{Name: "lost"}, Reason: clientcert.Revoked},
	})
	return g
}

func TestAKeyAndALinkMeetADemandedCertificate(t *testing.T) {
	for name, tc := range map[string]struct {
		mode, method, demand            string
		keyOnly, linkOnly, keyWithCert  int
		wrongKeyWithCert, keyAndRevoked int
	}{
		"only":             {method: domain.AccessMethodClientCert, keyOnly: 403, linkOnly: 200, keyWithCert: 200, wrongKeyWithCert: 200, keyAndRevoked: 403},
		"required":         {demand: domain.ClientCertRequired, keyOnly: 403, linkOnly: 403, keyWithCert: 200, wrongKeyWithCert: 401, keyAndRevoked: 403},
		"required, public": {mode: domain.AccessModePublic, demand: domain.ClientCertRequired, keyOnly: 403, linkOnly: 403, keyWithCert: 200, wrongKeyWithCert: 200, keyAndRevoked: 403},
		"accepted":         {demand: domain.ClientCertAccepted, keyOnly: 200, linkOnly: 200, keyWithCert: 200, wrongKeyWithCert: 200, keyAndRevoked: 200},
	} {
		t.Run(name, func(t *testing.T) {
			route := protectedRoute(echo(t))
			route.EffectiveMethod = tc.method
			if tc.mode != "" {
				route.EffectivePolicy.AccessMode = tc.mode
			}
			if tc.demand != "" {
				route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: tc.demand}
			}
			g := newWaysGate(t, route)
			key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone"})
			_, address := g.share(t, domain.SharedLink{Name: "Lena", MaxUses: 2})
			if opened := g.serveWithCert(noCert, http.MethodPost, address, nil).Code == http.StatusSeeOther; opened != (tc.linkOnly == http.StatusOK) {
				t.Errorf("the link opens without a certificate: %t", opened)
			}
			opened := g.serveWithCert(deviceCert, http.MethodPost, address, nil)
			if opened.Code != http.StatusSeeOther {
				t.Fatalf("the link does not open with a certificate: %d", opened.Code)
			}
			guest := opened.Result().Cookies()[0]
			withKey, wrongKey := http.Header{"X-Portlyn-Key": {key}}, http.Header{"X-Portlyn-Key": {key + "x"}}

			for what, got := range map[string][2]int{
				"a key":                     {g.serveWithCert(noCert, http.MethodGet, wiki+"/", withKey).Code, tc.keyOnly},
				"a link":                    {g.serveWithCert(noCert, http.MethodGet, wiki+"/", nil, guest).Code, tc.linkOnly},
				"a key and a certificate":   {g.serveWithCert(deviceCert, http.MethodGet, wiki+"/", withKey).Code, tc.keyWithCert},
				"a wrong key, a good cert":  {g.serveWithCert(deviceCert, http.MethodGet, wiki+"/", wrongKey).Code, tc.wrongKeyWithCert},
				"a key and a revoked cert":  {g.serveWithCert(revokedCert, http.MethodGet, wiki+"/", withKey).Code, tc.keyAndRevoked},
				"a link and a revoked cert": {g.serveWithCert(revokedCert, http.MethodGet, wiki+"/", nil, guest).Code, tc.linkOnly},
			} {
				if got[0] != got[1] {
					t.Errorf("%s: got %d, want %d", what, got[0], got[1])
				}
			}
		})
	}
}

// Somebody with a certificate keeps going when an earlier visit in the same
// browser is over.
func TestACertificateIsNotTiedToAnOldVisit(t *testing.T) {
	var g *gate
	tied := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { tied += len(g.manager.visits.ids()) }))
	t.Cleanup(upstream.Close)
	route := protectedRoute(upstream.URL)
	route.EffectiveMethod, route.EffectiveMethodConfig = domain.AccessMethodPIN, domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}
	g = newWaysGate(t, route)
	_, address := g.share(t, domain.SharedLink{})
	guest := g.open(t, address)
	if rec := g.serveWithCert(deviceCert, http.MethodGet, wiki+"/", nil, guest); rec.Code != http.StatusOK || tied != 0 {
		t.Fatalf("status %d, tied to %d visits", rec.Code, tied)
	}
	if rec := g.serveWithCert(noCert, http.MethodGet, wiki+"/", nil, guest); rec.Code != http.StatusOK || tied != 1 {
		t.Fatalf("status %d, a visit by link is followed %d times", rec.Code, tied)
	}
}

// Whatever way in somebody has, the checks before it come in the same order.
func TestEveryWayInPassesTheSameChecks(t *testing.T) {
	now := time.Now().UTC()
	later := domain.AccessWindow{StartTime: now.Add(2 * time.Hour).Format("15:04"), EndTime: now.Add(3 * time.Hour).Format("15:04")}
	layers := []struct {
		code  string
		apply func(*routing.RouteConfig)
	}{
		{"outside_access_window", func(r *routing.RouteConfig) { r.AccessWindows = []domain.AccessWindow{later} }},
		{"access denied", func(r *routing.RouteConfig) {
			r.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Methods: []string{http.MethodGet}, Sources: []string{"network:1"}}}
		}},
		{`"code":"maintenance"`, func(r *routing.RouteConfig) { r.Delivery.Maintenance = domain.Maintenance{On: true} }},
		{`"code":"paused"`, func(r *routing.RouteConfig) { r.Paused = true }},
		{"client address is refused: country_not_allowed", func(r *routing.RouteConfig) { r.AllowedCountries = []string{"FR"} }},
		{"client address is refused: network_not_allowed", func(r *routing.RouteConfig) { r.AllowCIDRs = []string{"network:2"} }},
		{"invalid_configuration", func(r *routing.RouteConfig) { r.TargetURL = "http://[" }},
	}
	route := protectedRoute(echo(t))
	route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}
	options := ManagerOptions{Limits: limits.Checker{
		Places:   fakePlaces{"203.0.113.5": {Country: "DE", HasCountries: true, HasOperators: true}},
		Networks: fakeNetworks{1: "203.0.113.5"},
	}}
	for applied := 0; applied <= len(layers); applied++ {
		if applied > 0 {
			layers[applied-1].apply(&route)
		}
		g := newKeyGate(t, options, route)
		g.manager.SetClientCertificates(fakeCerts{deviceCert: {Certificate: &domain.ClientCertificate{Name: "tablet"}}})
		key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone"})
		_, address := g.share(t, domain.SharedLink{MaxUses: 2})
		opened := httptest.NewRecorder()
		if err := g.auth.OpenMagicLink(t.Context(), opened, 3, strings.TrimSuffix(path.Base(address), "?service=3"), auth.Visitor{}); err != nil {
			t.Fatal(err)
		}
		guest := opened.Result().Cookies()[0]
		for way, rec := range map[string]*httptest.ResponseRecorder{
			"key":          g.serveWithCert(noCert, http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {key}}),
			"certificate":  g.serveWithCert(deviceCert, http.MethodGet, wiki+"/", nil),
			"link":         g.serveWithCert(noCert, http.MethodGet, wiki+"/", nil, guest),
			"opening link": g.serveWithCert(noCert, http.MethodPost, address, nil),
			"nothing":      g.serveWithCert(noCert, http.MethodGet, wiki+"/", nil),
		} {
			if applied > 0 {
				if want := layers[applied-1].code; !strings.Contains(rec.Body.String(), want) {
					t.Errorf("%s: want %q, got %d %s", way, want, rec.Code, rec.Body)
				}
				continue
			}
			want := map[string]int{"opening link": http.StatusSeeOther, "nothing": http.StatusUnauthorized}[way]
			if want == 0 {
				want = http.StatusOK
			}
			if rec.Code != want {
				t.Errorf("%s on an open service: got %d, want %d", way, rec.Code, want)
			}
		}
	}
}

func TestLockdownStopsEveryWayInButTheAccount(t *testing.T) {
	for name, method := range map[string]string{"account": "", "certificate": domain.AccessMethodClientCert} {
		t.Run(name, func(t *testing.T) {
			route := protectedRoute(echo(t))
			route.EffectiveMethod = method
			if method == "" {
				route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}
			}
			lock := newSwitch(t)
			g := newKeyGate(t, ManagerOptions{Lockdown: lock}, route)
			lena := &domain.User{ID: 7, Email: "lena@example.com", Role: domain.RoleViewer, Active: true}
			g.manager.SetClientCertificates(fakeCerts{lenaCert: {Certificate: &domain.ClientCertificate{Name: "phone"}, User: lena}})
			key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone"})
			_, address := g.share(t, domain.SharedLink{MaxUses: 1})
			_, unused := g.share(t, domain.SharedLink{MaxUses: 1})
			guest := g.open(t, address)
			_, landing := g.signIn(t, "lena@example.com", "wiki.other.test", wiki+"/")
			account := hostCookie(t, landing)
			withKey := http.Header{"X-Portlyn-Key": {key}}
			turn(t, lock, true)

			if rec := g.serveWithCert(lenaCert, http.MethodGet, wiki+"/", withKey); rec.Code != http.StatusServiceUnavailable || errorCode(rec) != "lockdown" {
				t.Errorf("a key: %d %s", rec.Code, rec.Body)
			}
			if rec := g.serveWithCert(lenaCert, http.MethodGet, wiki+"/", nil); rec.Code != http.StatusUnauthorized {
				t.Errorf("a certificate alone: %d", rec.Code)
			}
			if rec := g.serveWithCert(lenaCert, http.MethodGet, wiki+"/", nil, guest); rec.Code != http.StatusUnauthorized {
				t.Errorf("a visit by link: %d", rec.Code)
			}
			if rec := g.serveWithCert(lenaCert, http.MethodPost, unused, nil); rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 {
				t.Errorf("a new link: %d", rec.Code)
			}
			if rec := g.serveWithCert(lenaCert, http.MethodGet, wiki+"/", nil, account); rec.Code != http.StatusOK {
				t.Errorf("an account: %d %s", rec.Code, rec.Body)
			}
			want := http.StatusOK
			if method != "" {
				want = http.StatusForbidden
			}
			if rec := g.serveWithCert(noCert, http.MethodGet, wiki+"/", nil, account); rec.Code != want {
				t.Errorf("an account without a certificate: got %d, want %d", rec.Code, want)
			}

			turn(t, lock, false)
			if rec := g.serveWithCert(noCert, http.MethodGet, wiki+"/", nil, guest); rec.Code != http.StatusOK {
				t.Errorf("a visit by link after the lockdown: %d", rec.Code)
			}
			if rec := g.serveWithCert(noCert, http.MethodPost, unused, nil); rec.Code != http.StatusSeeOther {
				t.Errorf("the link was used up during the lockdown: %d", rec.Code)
			}
		})
	}
}

func TestLockdownCutsWhoeverCameWithoutSigningIn(t *testing.T) {
	stopped := make(chan string, 1)
	arrived := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.(http.Flusher).Flush()
		arrived <- struct{}{}
		select {
		case <-r.Context().Done():
			stopped <- r.URL.Path
		case <-time.After(300 * time.Millisecond):
			stopped <- "goes on"
		}
	}))
	t.Cleanup(upstream.Close)
	route := protectedRoute(upstream.URL)
	route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}
	lock := newSwitch(t)
	g := newKeyGate(t, ManagerOptions{Lockdown: lock}, route)
	lena := &domain.User{ID: 7, Email: "lena@example.com", Role: domain.RoleViewer, Active: true}
	g.manager.SetClientCertificates(fakeCerts{lenaCert: {Certificate: &domain.ClientCertificate{Name: "phone"}, User: lena}})
	key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone"})
	_, address := g.share(t, domain.SharedLink{})
	guest := g.open(t, address)
	_, landing := g.signIn(t, "lena@example.com", "wiki.other.test", wiki+"/")
	account := hostCookie(t, landing)

	for want, request := range map[string]func(){
		"/key":               func() { g.serveWithCert(noCert, http.MethodGet, wiki+"/key", http.Header{"X-Portlyn-Key": {key}}) },
		"/certificate":       func() { g.serveWithCert(lenaCert, http.MethodGet, wiki+"/certificate", nil) },
		"/link":              func() { g.serveWithCert(noCert, http.MethodGet, wiki+"/link", nil, guest) },
		"/link-with-account": func() { g.serveWithCert(noCert, http.MethodGet, wiki+"/link-with-account", nil, guest, account) },
		"goes on":            func() { g.serveWithCert(noCert, http.MethodGet, wiki+"/account", nil, account) },
	} {
		done := make(chan struct{})
		go func() { defer close(done); request() }()
		<-arrived
		turn(t, lock, true)
		if got := <-stopped; got != want {
			t.Errorf("%s: %s", want, got)
		}
		<-done
		turn(t, lock, false)
	}
}

func TestRequestLogSaysWhyALinkWasRefused(t *testing.T) {
	recorder, err := accesslog.New(accesslog.Options{Capacity: 5})
	if err != nil {
		t.Fatal(err)
	}
	route := protectedRoute(echo(t))
	route.BlockCIDRs = []string{"203.0.113.0/24"}
	g := newGate(t, ManagerOptions{AccessLog: recorder}, route)
	_, address := g.share(t, domain.SharedLink{})
	g.serve(http.MethodPost, address, nil)
	if entry := recorder.List(accesslog.Filter{}, 1)[0]; entry.Outcome != "denied" || entry.Reason != "blocked_network" {
		t.Fatalf("%+v", entry)
	}
}
