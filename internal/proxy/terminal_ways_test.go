package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/routing"
	"portlyn/internal/webterm"
)

const box = "https://" + boxHost

func TestOnlyAnAccountOpensATerminal(t *testing.T) {
	lena := &domain.User{ID: 7, Email: "lena@example.com", Role: domain.RoleAdmin, Active: true}
	for name, tc := range map[string]struct {
		method, demand     string
		nothing, noCertYet int
	}{
		"account":  {nothing: 401, noCertYet: 200},
		"accepted": {demand: domain.ClientCertAccepted, nothing: 401, noCertYet: 200},
		"required": {demand: domain.ClientCertRequired, nothing: 403, noCertYet: 403},
		"only":     {method: domain.AccessMethodClientCert, nothing: 403, noCertYet: 403},
	} {
		t.Run(name, func(t *testing.T) {
			g := newKeyGate(t, ManagerOptions{EmbeddedAdminUI: http.NotFoundHandler()}, terminalRoute(func(route *routing.RouteConfig) {
				route.EffectiveMethod = tc.method
				route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: tc.demand}
			}))
			g.manager.SetClientCertificates(fakeCerts{lenaCert: {Certificate: &domain.ClientCertificate{Name: "phone"}, User: lena}})
			key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone"})
			_, address := g.share(t, domain.SharedLink{MaxUses: 1})
			address = strings.Replace(address, wiki, box, 1)
			withKey := http.Header{"X-Portlyn-Key": {key}}
			preflight := http.Header{"Origin": {"https://a.test"}, "Access-Control-Request-Method": {"GET"}}
			_, landing := g.signIn(t, "lena@example.com", boxHost, "/")
			account := hostCookie(t, landing)

			if rec := g.serveWithCert(lenaCert, http.MethodPost, address, nil); rec.Code != http.StatusForbidden || len(rec.Result().Cookies()) != 0 {
				t.Errorf("a link: %d", rec.Code)
			}
			for what, got := range map[string][2]int{
				"a key":                 {g.serveWithCert(noCert, http.MethodGet, box+terminalInfoPath, withKey).Code, tc.nothing},
				"a preflight":           {g.serveWithCert(noCert, http.MethodOptions, box+"/", preflight).Code, tc.nothing},
				"a certificate":         {g.serveWithCert(lenaCert, http.MethodGet, box+terminalInfoPath, nil).Code, 401},
				"a certificate and key": {g.serveWithCert(lenaCert, http.MethodGet, box+terminalInfoPath, withKey).Code, 401},
				"an account":            {g.serveWithCert(noCert, http.MethodGet, box+terminalInfoPath, nil, account).Code, tc.noCertYet},
				"both":                  {g.serveWithCert(lenaCert, http.MethodGet, box+terminalInfoPath, nil, account).Code, 200},
				"a useless key as well": {g.serveWithCert(lenaCert, http.MethodGet, box+terminalInfoPath, withKey, account).Code, 200},
			} {
				if got[0] != got[1] {
					t.Errorf("%s: got %d, want %d", what, got[0], got[1])
				}
			}
			visits, err := g.auth.Visits(t.Context(), 3)
			if err != nil || len(visits) != 1 || visits[0].Email != "lena@example.com" {
				t.Errorf("who is in: %+v %v", visits, err)
			}
		})
	}
}

func TestEarlierVisitByLinkDoesNotOpenATerminal(t *testing.T) {
	g := newKeyGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	_, address := g.share(t, domain.SharedLink{MaxUses: 1})
	guest := g.open(t, address)
	g.manager.routes = newFakeRoutingStore(terminalRoute(func(route *routing.RouteConfig) { route.Host = "wiki.other.test" }))
	g.manager.cache = NewInMemoryConfigCache()
	g.manager.localCache.Purge()
	if rec := g.serve(http.MethodGet, wiki+terminalInfoPath, nil, guest); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestALockdownAndALostCertificateEndTerminals(t *testing.T) {
	lock := newSwitch(t)
	g := terminalGateWith(t, ManagerOptions{Lockdown: lock}, func(route *routing.RouteConfig) {
		route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertRequired}
	})
	certs := fakeCerts{deviceCert: {Certificate: &domain.ClientCertificate{Name: "tablet"}}}
	g.manager.SetClientCertificates(certs)
	login, landing := g.signIn(t, "lena@example.com", boxHost, "/")
	r := certRequest(deviceCert, http.MethodGet, box+terminalConnPath)
	r.AddCookie(hostCookie(t, landing))
	opened, _ := g.manager.matchRoute(t.Context(), boxHost, "/")
	var why webterm.Reason
	open := func() func() bool {
		refused := g.manager.terminalRefused(r, opened, login.User.ID)
		return func() bool {
			why = refused(t.Context(), opened.Service)
			return why == ""
		}
	}

	before := open()
	if !before() {
		t.Fatal("not allowed before")
	}
	turn(t, lock, true)
	during := open()
	if before() || why != webterm.Lockdown || !during() {
		t.Fatalf("a lockdown has to end the sessions of before, and only those: %q", why)
	}
	turn(t, lock, false)
	if !during() {
		t.Fatal("the end of a lockdown ends a session")
	}
	turn(t, lock, true)
	if during() {
		t.Fatal("the next lockdown does not end the session")
	}
	turn(t, lock, false)

	opened.Service.StaysOpen = true
	g.manager.localCache.Add(boxHost, []Route{opened})
	exempt := open()
	turn(t, lock, true)
	if !exempt() {
		t.Fatal("a service that stays open loses its sessions")
	}
	certs[deviceCert] = clientcert.Result{Certificate: &domain.ClientCertificate{Name: "tablet"}, Reason: clientcert.Revoked}
	if exempt() || why != webterm.AccessRemoved {
		t.Fatal("a revoked certificate keeps the session")
	}
}

func TestStrangersDoNotLearnWhereARedirectLeads(t *testing.T) {
	route := protectedRoute("https://secret.example.net")
	route.Delivery.Redirect = &domain.ServiceRedirect{KeepPath: true}
	route.Service.Delivery.Redirect = route.Delivery.Redirect
	g := newKeyGate(t, ManagerOptions{}, route)
	key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone", InAddress: true})
	preflight := http.Header{"Origin": {"https://a.test"}, "Access-Control-Request-Method": {"GET"}}
	for _, method := range []string{http.MethodOptions, http.MethodGet} {
		if rec := g.serve(method, wiki+"/", preflight); rec.Code != http.StatusUnauthorized || rec.Header().Get("Location") != "" {
			t.Errorf("%s: %d to %q", method, rec.Code, rec.Header().Get("Location"))
		}
	}
	rec := g.serve(http.MethodGet, wiki+"/a?x=1&portlyn_key="+key, nil)
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "https://secret.example.net/a?x=1" {
		t.Errorf("with a key: %d to %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestMaintenanceLetsTheOwnNetworkInAndNothingElse(t *testing.T) {
	lock := newSwitch(t)
	route := protectedRoute(echo(t))
	route.EffectivePolicy.AccessMode = domain.AccessModePublic
	route.Delivery.Maintenance = domain.Maintenance{On: true, Networks: []string{"network:1"}}
	route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Paths: []string{"/admin"}}}
	networks := fakeNetworks{1: "203.0.113.5"}
	g := newGate(t, ManagerOptions{Lockdown: lock, Limits: limits.Checker{Networks: networks}}, route)
	get := func(path string) *httptest.ResponseRecorder { return g.serve(http.MethodGet, wiki+path, nil) }

	if rec := get("/"); rec.Code != http.StatusOK {
		t.Errorf("own network: %d", rec.Code)
	}
	if rec := get("/admin"); rec.Code != http.StatusForbidden {
		t.Errorf("a rule: %d", rec.Code)
	}
	turn(t, lock, true)
	if rec := get("/"); rec.Code != http.StatusUnauthorized {
		t.Errorf("a lockdown: %d", rec.Code)
	}
	delete(networks, 1)
	if rec := get("/"); rec.Code != http.StatusServiceUnavailable || errorCode(rec) != "maintenance" {
		t.Errorf("another network: %d %s", rec.Code, rec.Body)
	}
}
