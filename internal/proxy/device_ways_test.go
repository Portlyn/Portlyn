package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"portlyn/internal/access"
	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
	"portlyn/internal/webterm"
)

// laptop is a device in the tunnel that can be taken away.
type laptop struct{ device *domain.Client }

func (l *laptop) find(context.Context, netip.Addr) (*domain.Client, bool) {
	return l.device, l.device != nil
}

func (g *gate) serveFrom(l *laptop, req *http.Request, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req.RemoteAddr = "10.42.0.7:4000"
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	FromTunnel(g.manager.Handler(), l.find).ServeHTTP(rec, req)
	return rec
}

func TestALockdownAsksDevicesToSignIn(t *testing.T) {
	lock := newSwitch(t)
	g := newGate(t, ManagerOptions{Lockdown: lock}, protectedRoute(echo(t)))
	login, landing := g.signIn(t, "lena@example.com", "wiki.other.test", wiki+"/")
	of := &laptop{&domain.Client{ID: 1, Name: "Laptop", UserID: &login.User.ID}}
	get := func(cookies ...*http.Cookie) int {
		return g.serveFrom(of, httptest.NewRequest(http.MethodGet, wiki+"/", nil), cookies...).Code
	}
	if got := get(); got != http.StatusOK {
		t.Fatalf("a device does not sign in: %d", got)
	}
	turn(t, lock, true)
	if got := get(); got != http.StatusUnauthorized {
		t.Errorf("a device during a lockdown: %d", got)
	}
	if got := get(hostCookie(t, landing)); got != http.StatusOK {
		t.Errorf("an account during a lockdown: %d", got)
	}
}

func TestADeviceDoesNotOpenATerminal(t *testing.T) {
	g := terminalGate(t, nil)
	login, landing := g.signIn(t, "lena@example.com", boxHost, "/")
	of := &laptop{&domain.Client{ID: 1, Name: "Laptop", UserID: &login.User.ID}}
	page := func(cookies ...*http.Cookie) int {
		return g.serveFrom(of, httptest.NewRequest(http.MethodGet, box+terminalInfoPath, nil), cookies...).Code
	}
	if got := page(); got != http.StatusUnauthorized {
		t.Errorf("a device alone: %d", got)
	}
	if got := page(hostCookie(t, landing)); got != http.StatusOK {
		t.Errorf("with an account: %d", got)
	}
}

func TestATerminalEndsWithItsDevice(t *testing.T) {
	g := terminalGate(t, func(route *routing.RouteConfig) { route.Service.DevicesOnly = true })
	login, landing := g.signIn(t, "lena@example.com", boxHost, "/")
	of := &laptop{&domain.Client{ID: 1, Name: "Laptop", UserID: &login.User.ID}}
	opened, _ := g.manager.matchRoute(t.Context(), boxHost, "/")
	var refused func(context.Context, domain.Service) webterm.Reason
	open := httptest.NewRequest(http.MethodGet, box+terminalConnPath, nil)
	open.RemoteAddr = "10.42.0.7:4000"
	open.AddCookie(hostCookie(t, landing))
	FromTunnel(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		refused = g.manager.terminalRefused(r, opened, login.User.ID)
	}), of.find).ServeHTTP(httptest.NewRecorder(), open)
	if refused(t.Context(), opened.Service) != "" {
		t.Fatal("not allowed with the device")
	}
	of.device = nil
	if refused(t.Context(), opened.Service) == "" {
		t.Fatal("goes on without the device")
	}
}

func TestOnlyDevicesHoldsForEveryWayIn(t *testing.T) {
	route := protectedRoute(echo(t))
	route.Service.DevicesOnly = true
	g := newKeyGate(t, ManagerOptions{}, route)
	key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone"})
	_, address := g.share(t, domain.SharedLink{MaxUses: 1})
	login, landing := g.signIn(t, "lena@example.com", "wiki.other.test", wiki+"/")
	account := hostCookie(t, landing)
	phone := &laptop{&domain.Client{ID: 2, Name: "Phone"}}

	outside := map[string]*httptest.ResponseRecorder{
		"key":       g.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {key}}),
		"account":   g.serve(http.MethodGet, wiki+"/", nil, account),
		"link":      g.serve(http.MethodPost, address, nil),
		"preflight": g.serve(http.MethodOptions, wiki+"/", http.Header{"Origin": {"https://a.example"}, "Access-Control-Request-Method": {"GET"}}),
	}
	for name, rec := range outside {
		if rec.Code != http.StatusForbidden || errorCode(rec) != "devices_only" {
			t.Errorf("%s from outside: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := g.serveFrom(phone, httptest.NewRequest(http.MethodPost, address, nil)); rec.Code != http.StatusSeeOther {
		t.Errorf("the link was used up from outside: %d", rec.Code)
	}
	if rec := g.serveFrom(phone, httptest.NewRequest(http.MethodGet, wiki+"/", nil)); rec.Code != http.StatusUnauthorized {
		t.Errorf("a device of nobody signs in: %d", rec.Code)
	}
	phone.device.UserID = &login.User.ID
	if rec := g.serveFrom(phone, httptest.NewRequest(http.MethodGet, wiki+"/", nil)); rec.Code != http.StatusOK {
		t.Errorf("a device of Lena: %d", rec.Code)
	}
}

func TestADeviceIsNotTiedToAnOldVisit(t *testing.T) {
	g := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	login, landing := g.signIn(t, "lena@example.com", "wiki.other.test", wiki+"/")
	of := &laptop{&domain.Client{ID: 1, Name: "Laptop", UserID: &login.User.ID}}
	if err := g.auth.RevokeSession(t.Context(), login.User.ID, login.Session.ID); err != nil {
		t.Fatal(err)
	}
	if rec := g.serveFrom(of, httptest.NewRequest(http.MethodGet, wiki+"/", nil), hostCookie(t, landing)); rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	if visits := g.visits(t); len(visits) != 0 {
		t.Fatalf("a device counts as a visit with an account: %+v", visits)
	}
}

func TestRequestLogNamesTheWayIn(t *testing.T) {
	recorder, err := accesslog.New(accesslog.Options{Capacity: 50})
	if err != nil {
		t.Fatal(err)
	}
	route := protectedRoute(echo(t))
	route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}
	route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleAllow, Paths: []string{"/open"}}}
	pin := protectedRoute(echo(t))
	pin.ID, pin.ServiceID, pin.Service.ID, pin.Host = "4", 4, 4, "pin.other.test"
	pin.EffectiveMethod = domain.AccessMethodPIN
	g := newKeyGate(t, ManagerOptions{AccessLog: recorder}, route, pin)
	login, landing := g.signIn(t, "lena@example.com", "wiki.other.test", wiki+"/")
	g.manager.SetClientCertificates(fakeCerts{lenaCert: {Certificate: &domain.ClientCertificate{Name: "tablet"}, User: login.User}})
	key, _ := g.addKey(t, domain.ServiceKey{Name: "Phone"})
	_, address := g.share(t, domain.SharedLink{})
	guest := g.open(t, address)
	of := &laptop{&domain.Client{ID: 1, Name: "Laptop", UserID: &login.User.ID}}
	latest := func() accesslog.Entry { return recorder.List(accesslog.Filter{}, 1)[0] }

	for _, tc := range []struct {
		way  string
		ask  func()
		user string
	}{
		{access.WayAccount, func() { g.serve(http.MethodGet, wiki+"/", nil, hostCookie(t, landing)) }, "lena@example.com"},
		{access.WayDevice, func() { g.serveFrom(of, httptest.NewRequest(http.MethodGet, wiki+"/", nil)) }, "lena@example.com"},
		{access.WayKey, func() { g.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {key}}) }, ""},
		{access.WayLink, func() { g.serve(http.MethodGet, wiki+"/", nil, guest) }, ""},
		{access.WayCertificate, func() { g.serveWithCert(lenaCert, http.MethodGet, wiki+"/", nil) }, "lena@example.com"},
		{access.WayRule, func() { g.serve(http.MethodGet, wiki+"/open", nil) }, ""},
		{"", func() { g.serve(http.MethodGet, wiki+"/", nil) }, ""},
		{"", func() { g.serve(http.MethodGet, "https://pin.other.test/", nil) }, ""},
	} {
		tc.ask()
		if entry := latest(); entry.Way != tc.way || entry.UserEmail != tc.user {
			t.Errorf("%q: %+v", tc.way, entry)
		}
	}
	if entry := latest(); entry.Reason != "login_required" {
		t.Errorf("%+v", entry)
	}
}

func TestEveryPageOfTheProxyIsTranslated(t *testing.T) {
	route := Route{ServiceName: "Fotos"}
	pages := map[string]visitorPage{
		"paused": {Title: say("page.paused", "service", "Fotos"), Text: say("page.tryLater")}, "maintenance": maintenancePage(route, time.Now()),
		"missing certificate": certificatePage(route, "client_cert_missing", true), "expired certificate": certificatePage(route, "client_cert_expired", true),
		"certificate behind a proxy": certificatePage(route, certBehindProxy, true), "without https": certificatePage(route, "client_cert_missing", false),
	}
	for name, page := range pages {
		english := page.Title.in("en") + page.Text.in("en") + page.Note.in("en")
		for _, language := range []string{"de", "es", "fr", "it", "nl", "pl", "pt"} {
			if got := page.Title.in(language) + page.Text.in(language) + page.Note.in(language); got == english || strings.HasPrefix(got, "page.") {
				t.Errorf("%s in %s: %s", name, language, got)
			}
		}
	}
}
