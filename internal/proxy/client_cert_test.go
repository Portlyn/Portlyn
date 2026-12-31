package proxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
)

// fakeCerts knows certificates by their first byte.
type fakeCerts map[byte]clientcert.Result

func (f fakeCerts) Check(_ context.Context, peer []*x509.Certificate) clientcert.Result {
	if len(peer) == 0 {
		return clientcert.Result{Reason: clientcert.Missing}
	}
	return f[peer[0].Raw[0]]
}

const (
	noCert byte = iota
	deviceCert
	lenaCert
	revokedCert
)

func certGate(t *testing.T, mode, method, demand string) func(cert byte, change func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	route := protectedRoute(echo(t))
	route.EffectivePolicy = domain.AccessPolicy{AccessMode: mode, AllowedRoles: domain.JSONStringSlice{domain.RoleViewer}}
	route.EffectiveMethod = method
	if demand != "" {
		route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: demand}
	}
	route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleAllow, Paths: []string{"/hook"}}}
	gate := newGate(t, ManagerOptions{TrustedProxyCIDRs: []string{"10.0.0.0/8"}}, route)
	lena := &domain.User{ID: 7, Email: "lena@example.com", Role: domain.RoleViewer, Active: true}
	gate.manager.SetClientCertificates(fakeCerts{
		deviceCert:  {Certificate: &domain.ClientCertificate{Name: "tablet"}},
		lenaCert:    {Certificate: &domain.ClientCertificate{Name: "phone"}, User: lena},
		revokedCert: {Certificate: &domain.ClientCertificate{Name: "lost"}, Reason: clientcert.Revoked},
	})
	if !gate.manager.AsksForClientCert(context.Background(), route.Host) || gate.manager.AsksForClientCert(context.Background(), "blog.other.test") {
		t.Fatal("the wrong hosts ask for a certificate")
	}
	return func(cert byte, change func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "https://wiki.other.test/", nil)
		req.RemoteAddr = "203.0.113.5:12345"
		req.TLS = &tls.ConnectionState{ServerName: "wiki.other.test"}
		if cert != noCert {
			req.TLS.PeerCertificates = []*x509.Certificate{{Raw: []byte{cert}}}
		}
		if change != nil {
			change(req)
		}
		rec := httptest.NewRecorder()
		gate.manager.Handler().ServeHTTP(rec, req)
		return rec
	}
}

func TestClientCertificateDecides(t *testing.T) {
	const required, accepted = domain.ClientCertRequired, domain.ClientCertAccepted
	const signedIn, public, restricted = domain.AccessModeAuthenticated, domain.AccessModePublic, domain.AccessModeRestricted
	for _, tc := range []struct {
		name, mode, method, demand string
		cert                       byte
		want                       int
	}{
		{"only, without", signedIn, domain.AccessMethodClientCert, "", noCert, 403},
		{"only, revoked", signedIn, domain.AccessMethodClientCert, "", revokedCert, 403},
		{"only, good", signedIn, domain.AccessMethodClientCert, "", deviceCert, 200},
		{"only some people, a device", restricted, domain.AccessMethodClientCert, "", deviceCert, 403},
		{"only some people, one of them", restricted, domain.AccessMethodClientCert, "", lenaCert, 200},
		{"in addition, without", signedIn, "", required, noCert, 403},
		{"in addition, still signs in", signedIn, "", required, deviceCert, 401},
		{"in addition to a PIN", signedIn, domain.AccessMethodPIN, required, lenaCert, 401},
		{"in addition, public", public, "", required, noCert, 403},
		{"in addition, public with one", public, "", required, deviceCert, 200},
		{"instead, without", signedIn, "", accepted, noCert, 401},
		{"instead, revoked", signedIn, "", accepted, revokedCert, 401},
		{"instead, good", signedIn, "", accepted, deviceCert, 200},
		{"instead of a PIN", signedIn, domain.AccessMethodPIN, accepted, deviceCert, 200},
		{"instead, restricted, a device", restricted, "", accepted, deviceCert, 401},
		{"instead, restricted, a person", restricted, "", accepted, lenaCert, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serve := certGate(t, tc.mode, tc.method, tc.demand)
			rec := serve(tc.cert, nil)
			if rec.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", rec.Code, tc.want, rec.Body)
			}
			if rec.Code == http.StatusForbidden && tc.cert != deviceCert && rec.Header().Get("Connection") != "close" {
				t.Error("the browser would not be asked again")
			}
		})
	}
}

func TestClientCertificateBelongsToTheConnection(t *testing.T) {
	serve := certGate(t, domain.AccessModeAuthenticated, domain.AccessMethodClientCert, "")
	if rec := serve(deviceCert, func(r *http.Request) { r.TLS.ServerName = "blog.other.test" }); rec.Code != http.StatusMisdirectedRequest {
		t.Errorf("a connection for another host: %d", rec.Code)
	}
	if rec := serve(deviceCert, func(r *http.Request) {
		r.RemoteAddr = "10.0.0.2:4711"
		r.Header.Set("X-Forwarded-For", "203.0.113.5")
	}); rec.Code != http.StatusForbidden {
		t.Errorf("the certificate of a proxy in front: %d", rec.Code)
	}
	if rec := serve(noCert, func(r *http.Request) {
		r.RemoteAddr = "10.0.0.2:4711"
		r.TLS.ServerName = "hub.internal"
		r.Header.Set("X-Forwarded-For", "203.0.113.5")
	}); rec.Code != http.StatusForbidden {
		t.Errorf("a proxy in front that connects by another name: %d", rec.Code)
	}
	if rec := serve(noCert, func(r *http.Request) { r.TLS = nil }); rec.Code != http.StatusForbidden {
		t.Errorf("without TLS: %d", rec.Code)
	}
	if rec := serve(noCert, func(r *http.Request) { r.URL.Path = "/hook" }); rec.Code != http.StatusOK {
		t.Errorf("a rule that lets everybody in: %d", rec.Code)
	}
}

func TestDeviceWithoutPersonKeepsWhoIsSignedIn(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("user=" + r.Header.Get("X-Portlyn-User-Email")))
	}))
	t.Cleanup(upstream.Close)
	route := protectedRoute(upstream.URL)
	route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertAccepted}
	gate := newGate(t, ManagerOptions{}, route)
	gate.manager.SetClientCertificates(fakeCerts{deviceCert: {Certificate: &domain.ClientCertificate{Name: "tablet"}}})
	_, handover := gate.signIn(t, "lena@example.com", route.Host, "/")
	req := httptest.NewRequest(http.MethodGet, "https://"+route.Host+"/", nil)
	req.TLS = &tls.ConnectionState{ServerName: route.Host, PeerCertificates: []*x509.Certificate{{Raw: []byte{deviceCert}}}}
	req.AddCookie(hostCookie(t, handover))
	rec := httptest.NewRecorder()
	gate.manager.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.HasSuffix(rec.Body.String(), "user=lena@example.com") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
