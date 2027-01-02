package proxy

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
)

const (
	certBehindProxy = "client_cert_behind_proxy"
	misdirected     = "misdirected"
)

// ClientCertChecker knows the certificates of devices.
type ClientCertChecker interface {
	Check(ctx context.Context, peer []*x509.Certificate) clientcert.Result
}

// SetClientCertificates is called before the first request.
func (m *Manager) SetClientCertificates(checker ClientCertChecker) {
	m.clientCerts = checker
}

// AsksForClientCert tells whether a service on the host takes certificates.
func (m *Manager) AsksForClientCert(ctx context.Context, host string) bool {
	routes, err := m.resolveRoutesForHost(ctx, host)
	if err != nil {
		return false
	}
	for _, route := range routes {
		if route.Terms.CertificateDemand() != "" {
			return true
		}
	}
	return false
}

type clientCertKey struct{}

// clientCertName is for the request log.
func clientCertName(r *http.Request) string {
	if item := knownClientCert(r); item != nil {
		return item.Name
	}
	return ""
}

func knownClientCert(r *http.Request) *domain.ClientCertificate {
	item, _ := r.Context().Value(clientCertKey{}).(*domain.ClientCertificate)
	return item
}

func withClientCertName(r *http.Request, result clientcert.Result) *http.Request {
	if result.Certificate == nil {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), clientCertKey{}, result.Certificate))
}

// madeForAnotherHost is about a connection that the browser uses again, because
// another host has the same server certificate. It was never asked for a client
// certificate, or for something else.
func (m *Manager) madeForAnotherHost(r *http.Request) bool {
	return !m.endsAtProxy(r) && r.TLS != nil && r.TLS.ServerName != "" && normalizeHost(r.TLS.ServerName) != normalizeHost(r.Host)
}

func refuseCertificate(w http.ResponseWriter, r *http.Request, route Route, reason string) {
	// The next try needs a new connection, only then the browser is asked again.
	w.Header().Set("Connection", "close")
	refuse(w, r, http.StatusForbidden, reason, "this service needs a valid client certificate", certificatePage(route, reason, r.TLS != nil))
}

// endsAtProxy tells whether the connection was made by a proxy in front. Its name
// and its certificate are those of the proxy, not of the visitor.
func (m *Manager) endsAtProxy(r *http.Request) bool {
	return forwardingHeader(r) != "" && m.requestFromTrustedProxy(r)
}

func (m *Manager) clientCertOf(r *http.Request) clientcert.Result {
	var state tls.ConnectionState
	if r.TLS != nil {
		state = *r.TLS
	}
	if m.endsAtProxy(r) || forwardingHeader(r) != "" && len(state.PeerCertificates) == 0 {
		return clientcert.Result{Reason: certBehindProxy}
	}
	if m.clientCerts == nil {
		return clientcert.Result{Reason: clientcert.Unknown}
	}
	return m.clientCerts.Check(r.Context(), state.PeerCertificates)
}

func certificatePage(route Route, reason string, encrypted bool) visitorPage {
	page := visitorPage{Title: say("page.needsCertificate", "service", route.ServiceName), Text: say("page.certificateInvalid"), Retry: true}
	switch {
	case reason == certBehindProxy:
		page.Text = say("page.certificateBehindProxy")
	case !encrypted:
		page.Text = say("page.openWithHTTPS")
	case reason == clientcert.Missing:
		page.Text = say("page.installCertificate")
	case reason == clientcert.Expired:
		page.Text = say("page.certificateExpired")
	}
	return page
}
