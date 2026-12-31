package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

func TestDevicesKeysAndCertificatesAreInToo(t *testing.T) {
	r := newRunning(t, ManagerOptions{}, func(route *routing.RouteConfig) {
		route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}
	})
	g := r.gate
	login, _ := g.signIn(t, "lena@example.com", "wiki.other.test", "/")
	lena := login.User
	value, key := g.addKey(t, domain.ServiceKey{Name: "Player"})
	device := &domain.Client{Name: "Laptop", UserID: &lena.ID, Enabled: true}
	authority := &domain.ClientAuthority{Name: "Home"}
	for _, item := range []any{device, authority} {
		if err := g.db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	certificate := &domain.ClientCertificate{Name: "Tablet", AuthorityID: authority.ID, Fingerprint: "f", Identity: "i", UserID: &lena.ID, ExpiresAt: time.Now().Add(time.Hour)}
	if err := g.db.Create(certificate).Error; err != nil {
		t.Fatal(err)
	}
	g.manager.SetClientCertificates(fakeCerts{deviceCert: {Certificate: certificate, User: lena}, noCert: {Reason: clientcert.Missing}})

	for name, tc := range map[string]struct {
		request func()
		id      uint
		email   string
		end     func() error
	}{
		"device": {func() { g.serveFrom(&laptop{device}, httptest.NewRequest(http.MethodGet, wiki+"/", nil)) }, device.ID, lena.Email,
			func() error { return g.db.Model(device).Update("enabled", false).Error }},
		"key": {func() { g.serve(http.MethodGet, wiki+"/", http.Header{"X-Portlyn-Key": {value}}) }, key.ID, "",
			func() error { return g.db.Delete(key).Error }},
		"certificate": {func() { g.serveWithCert(deviceCert, http.MethodGet, wiki+"/", nil) }, certificate.ID, lena.Email,
			func() error { return g.db.Model(certificate).Update("revoked_at", time.Now().UTC()).Error }},
	} {
		if r.cut(t, tc.request, func() { g.manager.cutEndedVisits(t.Context()) }) {
			t.Errorf("%s: cut without a reason", name)
		}
		visits := g.visits(t)
		if len(visits) != 1 || visits[0].Method != name || visits[0].SourceID == nil || *visits[0].SourceID != tc.id || visits[0].SourceName == "" || visits[0].Email != tc.email {
			t.Fatalf("%s: %+v", name, visits)
		}
		if !r.cut(t, tc.request, func() {
			if err := tc.end(); err != nil {
				t.Error(err)
			}
			g.manager.cutEndedVisits(t.Context())
		}) {
			t.Errorf("%s: goes on after the end", name)
		}
		if left := g.visits(t); len(left) != 0 {
			t.Errorf("%s: still in: %+v", name, left)
		}
	}
}
