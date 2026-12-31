package proxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
)

type visit struct {
	host    string
	method  string
	header  http.Header
	address string
}

// serveInTunnel answers as if the request came in through a listener on the tunnel address.
func (g *gate) serveInTunnel(devices map[string]*domain.Client, v visit) *httptest.ResponseRecorder {
	if v.method == "" {
		v.method = http.MethodGet
	}
	if v.address == "" {
		v.address = "10.42.0.7:4000"
	}
	req := httptest.NewRequest(v.method, "https://"+v.host+"/", nil)
	req.RemoteAddr = v.address
	for name, values := range v.header {
		req.Header[name] = values
	}
	rec := httptest.NewRecorder()
	FromTunnel(g.manager.Handler(), func(_ context.Context, addr netip.Addr) (*domain.Client, bool) {
		device, ok := devices[addr.String()]
		return device, ok
	}).ServeHTTP(rec, req)
	return rec
}

func (g *gate) person(t *testing.T, email, role string) *domain.User {
	t.Helper()
	user := &domain.User{Email: email, Role: role, Active: true, AuthProvider: domain.AuthProviderLocal}
	if err := g.users.Create(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	return user
}

func TestDeviceSignsItsPersonIn(t *testing.T) {
	counted := 0
	recorder, err := accesslog.New(accesslog.Options{Capacity: 20, Observe: func(entry accesslog.Entry) {
		if strings.HasPrefix(entry.RemoteAddr, "10.42.0.") {
			counted++
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	target := echo(t)
	open := protectedRoute(target)
	asked := protectedRoute(target)
	asked.ID, asked.ServiceID, asked.Host, asked.Service.DeviceSignInDisabled = "4", 4, "asked.other.test", true
	grouped := protectedRoute(target)
	grouped.ID, grouped.ServiceID, grouped.Host = "5", 5, "grouped.other.test"
	grouped.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedRoles: domain.JSONStringSlice{domain.RoleAdmin}}
	pin := protectedRoute(target)
	pin.ID, pin.ServiceID, pin.Host, pin.EffectiveMethod = "6", 6, "pin.other.test", domain.AccessMethodPIN
	sso := protectedRoute(target)
	sso.ID, sso.ServiceID, sso.Host, sso.EffectiveMethod = "7", 7, "sso.other.test", domain.AccessMethodOIDCOnly
	named := protectedRoute(target)
	named.ID, named.ServiceID, named.Host = "8", 8, "named.other.test"
	named.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{1}}
	g := newGate(t, ManagerOptions{AccessLog: recorder}, open, asked, grouped, pin, sso, named)

	lena := g.person(t, "lena@example.com", domain.RoleViewer)
	waiting := &domain.User{Email: "max@example.com", Role: domain.RoleViewer, AwaitingApproval: true, AuthProvider: domain.AuthProviderOIDC}
	if err := g.users.Create(context.Background(), waiting); err != nil || lena.ID != 1 {
		t.Fatal(lena.ID, err)
	}
	root := g.person(t, "root@example.com", domain.RoleAdmin)
	devices := map[string]*domain.Client{
		"10.42.0.7":  {ID: 1, Name: "Phone", UserID: &lena.ID},
		"10.42.0.8":  {ID: 2, Name: "Printer"},
		"10.42.0.9":  {ID: 3, Name: "Laptop", UserID: &root.ID},
		"10.42.0.10": {ID: 4, Name: "Tablet", UserID: &waiting.ID},
	}
	for name, tc := range map[string]struct {
		visit visit
		want  int
	}{
		"her phone":               {visit{host: "wiki.other.test"}, http.StatusOK},
		"a device of nobody":      {visit{host: "wiki.other.test", address: "10.42.0.8:1"}, http.StatusUnauthorized},
		"a node":                  {visit{host: "wiki.other.test", address: "10.42.0.2:1"}, http.StatusUnauthorized},
		"turned off":              {visit{host: "asked.other.test"}, http.StatusUnauthorized},
		"not in the role":         {visit{host: "grouped.other.test"}, http.StatusForbidden},
		"in the role":             {visit{host: "grouped.other.test", address: "10.42.0.9:1"}, http.StatusOK},
		"named directly":          {visit{host: "named.other.test"}, http.StatusOK},
		"not named":               {visit{host: "named.other.test", address: "10.42.0.9:1"}, http.StatusForbidden},
		"waits for approval":      {visit{host: "wiki.other.test", address: "10.42.0.10:1"}, http.StatusUnauthorized},
		"pin":                     {visit{host: "pin.other.test"}, http.StatusUnauthorized},
		"single sign-on only":     {visit{host: "sso.other.test"}, http.StatusUnauthorized},
		"form on another site":    {visit{host: "wiki.other.test", method: http.MethodPost, header: http.Header{"Sec-Fetch-Site": {"cross-site"}, "Sec-Fetch-Mode": {"navigate"}}}, http.StatusUnauthorized},
		"form without metadata":   {visit{host: "wiki.other.test", method: http.MethodPost, header: http.Header{"Origin": {"https://evil.example"}}}, http.StatusUnauthorized},
		"link on another site":    {visit{host: "wiki.other.test", header: http.Header{"Sec-Fetch-Site": {"cross-site"}, "Sec-Fetch-Mode": {"navigate"}, "Sec-Fetch-Dest": {"document"}}}, http.StatusOK},
		"frame on another site":   {visit{host: "wiki.other.test", header: http.Header{"Sec-Fetch-Site": {"cross-site"}, "Sec-Fetch-Mode": {"navigate"}, "Sec-Fetch-Dest": {"iframe"}}}, http.StatusUnauthorized},
		"form of the same origin": {visit{host: "wiki.other.test", method: http.MethodPost, header: http.Header{"Origin": {"https://wiki.other.test"}}}, http.StatusOK},
	} {
		if rec := g.serveInTunnel(devices, tc.visit); rec.Code != tc.want {
			t.Errorf("%s: got %d, want %d", name, rec.Code, tc.want)
		}
	}
	if counted != 16 {
		t.Errorf("the totals saw %d of 16 requests through the tunnel", counted)
	}
	found := false
	for _, entry := range recorder.List(accesslog.Filter{Query: "phone"}, 20) {
		found = found || entry.Device == "Phone" && entry.UserEmail == lena.Email
	}
	if !found {
		t.Error("the request log does not name the device")
	}
	for name, tc := range map[string]struct {
		filter accesslog.Filter
		want   string
	}{
		"device": {accesslog.Filter{DeviceID: 2}, "Printer"},
		"person": {accesslog.Filter{UserID: waiting.ID}, "Tablet"},
	} {
		if got := recorder.List(tc.filter, 20); len(got) != 1 || got[0].Device != tc.want {
			t.Errorf("filter by %s: %+v", name, got)
		}
	}
	asks := 0
	for _, entry := range recorder.List(accesslog.Filter{UserID: lena.ID, Outcome: accesslog.ResultSignIn}, 20) {
		if entry.Device == "Phone" && entry.UserID == nil {
			asks++
		}
	}
	if asks == 0 {
		t.Error("what her phone asked for without being signed in is not found under her name")
	}

	// The same address outside the tunnel says nothing.
	req := httptest.NewRequest(http.MethodGet, "https://wiki.other.test/", nil)
	req.RemoteAddr = "10.42.0.7:4000"
	rec := httptest.NewRecorder()
	g.manager.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("an address next to the hub counts as a device: %d", rec.Code)
	}

	if err := g.users.UpdateColumns(context.Background(), lena.ID, map[string]any{"active": false}); err != nil {
		t.Fatal(err)
	}
	if rec := g.serveInTunnel(devices, visit{host: "wiki.other.test"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("a deactivated person is still in: %d", rec.Code)
	}
}

func TestDeviceDoesNotReplaceTheSecondFactor(t *testing.T) {
	g := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	root := g.person(t, "root@example.com", domain.RoleAdmin)
	if err := g.db.Create(&domain.AppSettings{ID: 1, RequireMFAForAdmins: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := g.users.UpdateColumns(context.Background(), root.ID, map[string]any{"mfa_enabled": true}); err != nil {
		t.Fatal(err)
	}
	devices := map[string]*domain.Client{"10.42.0.7": {ID: 1, Name: "Laptop", UserID: &root.ID}}
	if rec := g.serveInTunnel(devices, visit{host: "wiki.other.test"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
	if err := g.db.Migrator().DropTable(&domain.AppSettings{}); err != nil {
		t.Fatal(err)
	}
	if rec := g.serveInTunnel(devices, visit{host: "wiki.other.test"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d although nobody knows whether a second factor is needed", rec.Code)
	}
}

func TestServiceOnlyForDevices(t *testing.T) {
	route := protectedRoute(echo(t))
	route.EffectivePolicy.AccessMode = domain.AccessModePublic
	route.Service.DevicesOnly = true
	route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleAllow}}
	g := newGate(t, ManagerOptions{}, route)
	if rec := g.serve(http.MethodGet, "https://wiki.other.test/", nil); rec.Code != http.StatusForbidden {
		t.Errorf("open from outside: %d", rec.Code)
	}
	devices := map[string]*domain.Client{"10.42.0.7": {ID: 1, Name: "Phone"}}
	if rec := g.serveInTunnel(devices, visit{host: "wiki.other.test"}); rec.Code != http.StatusOK {
		t.Errorf("closed for a device: %d", rec.Code)
	}
	if rec := g.serveInTunnel(devices, visit{host: "wiki.other.test", address: "10.42.0.2:1"}); rec.Code != http.StatusForbidden {
		t.Errorf("open for a node: %d", rec.Code)
	}
}

func TestDevicesAreNotLocal(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("dashboard")) })
	g := newGate(t, ManagerOptions{BootstrapAdminEnabled: true, EmbeddedAdminUI: ui, TrustedProxyCIDRs: []string{"10.0.0.0/8"}})
	devices := map[string]*domain.Client{"10.42.0.7": {ID: 1, Name: "Phone"}}
	for _, header := range []http.Header{nil, {"X-Forwarded-For": {"127.0.0.1"}}} {
		if rec := g.serveInTunnel(devices, visit{host: "10.42.0.1", header: header}); rec.Code != http.StatusForbidden {
			t.Errorf("the setup dashboard opens for a device: %d", rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "https://wiki.other.test/", nil)
	req.RemoteAddr = "10.42.0.7:4000"
	req.Header.Set("X-Forwarded-For", "203.0.113.5")
	FromTunnel(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if got := g.manager.authoritativeClientIP(r); got != "10.42.0.7" {
			t.Errorf("a device can claim the address %s", got)
		}
	}), func(context.Context, netip.Addr) (*domain.Client, bool) { return devices["10.42.0.7"], true }).ServeHTTP(httptest.NewRecorder(), req)
}
