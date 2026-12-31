package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"testing"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

// serveWithCert is serve for a device that shows a certificate.
func (g *gate) serveWithCert(cert byte, target string, header http.Header, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.RemoteAddr = "203.0.113.5:12345"
	req.TLS = &tls.ConnectionState{ServerName: req.Host}
	if cert != noCert {
		req.TLS.PeerCertificates = []*x509.Certificate{{Raw: []byte{cert}}}
	}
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
			_, address := g.share(t, domain.SharedLink{Name: "Lena"})
			guest := g.open(t, address)
			withKey, wrongKey := http.Header{"X-Portlyn-Key": {key}}, http.Header{"X-Portlyn-Key": {key + "x"}}

			for what, got := range map[string][2]int{
				"a key":                     {g.serveWithCert(noCert, wiki+"/", withKey).Code, tc.keyOnly},
				"a link":                    {g.serveWithCert(noCert, wiki+"/", nil, guest).Code, tc.linkOnly},
				"a key and a certificate":   {g.serveWithCert(deviceCert, wiki+"/", withKey).Code, tc.keyWithCert},
				"a wrong key, a good cert":  {g.serveWithCert(deviceCert, wiki+"/", wrongKey).Code, tc.wrongKeyWithCert},
				"a key and a revoked cert":  {g.serveWithCert(revokedCert, wiki+"/", withKey).Code, tc.keyAndRevoked},
				"a link and a revoked cert": {g.serveWithCert(revokedCert, wiki+"/", nil, guest).Code, tc.linkOnly},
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
	if rec := g.serveWithCert(deviceCert, wiki+"/", nil, guest); rec.Code != http.StatusOK || tied != 0 {
		t.Fatalf("status %d, tied to %d visits", rec.Code, tied)
	}
	if rec := g.serveWithCert(noCert, wiki+"/", nil, guest); rec.Code != http.StatusOK || tied != 1 {
		t.Fatalf("status %d, a visit by link is followed %d times", rec.Code, tied)
	}
}
