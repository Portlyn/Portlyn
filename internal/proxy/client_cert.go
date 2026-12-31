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

func (r Route) clientCertDemand() string {
	return domain.ClientCertDemand(r.EffectiveMethod, r.EffectiveMethodConfig)
}

// AsksForClientCert tells whether a service on the host takes certificates.
func (m *Manager) AsksForClientCert(ctx context.Context, host string) bool {
	routes, err := m.resolveRoutesForHost(ctx, host)
	if err != nil {
		return false
	}
	for _, route := range routes {
		if route.clientCertDemand() != "" {
			return true
		}
	}
	return false
}

type clientCertKey struct{}

// clientCertName is for the request log.
func clientCertName(r *http.Request) string {
	name, _ := r.Context().Value(clientCertKey{}).(string)
	return name
}

// checkClientCert returns the result when the certificate stands for a sign-in,
// and the reason when it refused the request.
func (m *Manager) checkClientCert(w http.ResponseWriter, r **http.Request, route Route) (opened *clientcert.Result, refused string) {
	demand := route.clientCertDemand()
	if demand == "" {
		return nil, ""
	}
	req := *r
	// A browser may reuse a connection for another host with the same server
	// certificate. That one was never asked, or for something else.
	if !m.endsAtProxy(req) && req.TLS != nil && req.TLS.ServerName != "" && normalizeHost(req.TLS.ServerName) != normalizeHost(req.Host) {
		writeProxyError(w, http.StatusMisdirectedRequest, misdirected, "this connection was made for another host")
		return nil, misdirected
	}
	result := m.clientCertOf(req)
	if result.Certificate != nil {
		*r = req.WithContext(context.WithValue(req.Context(), clientCertKey{}, result.Certificate.Name))
	}
	switch {
	case demand == domain.ClientCertAccepted:
		if result.Reason != "" || route.EffectivePolicy.AccessMode == domain.AccessModeRestricted && !AllowedByRestrictedPolicy(result.User, result.GroupIDs, route.EffectivePolicy) {
			return nil, ""
		}
		return &result, ""
	case result.Reason == "" && demand == domain.ClientCertOnly:
		return &result, ""
	case result.Reason == "":
		return nil, ""
	case demand == domain.ClientCertOnly && m.openedBySharedLink(req, route):
		return nil, ""
	}
	// The next try needs a new connection, only then the browser is asked again.
	w.Header().Set("Connection", "close")
	refuse(w, req, http.StatusForbidden, result.Reason, "this service needs a valid client certificate", certificatePage(route, result.Reason, req.TLS != nil))
	return nil, result.Reason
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
	page := visitorPage{Title: route.ServiceName + " needs a certificate", Text: "The certificate of this device is not valid here.", Retry: true}
	switch {
	case reason == certBehindProxy:
		page.Text = "Certificates do not get through the proxy in front of this page."
	case !encrypted:
		page.Text = "Open this page with https."
	case reason == clientcert.Missing:
		page.Text = "Install the certificate for this device, then try again."
	case reason == clientcert.Expired:
		page.Text = "The certificate of this device has expired."
	}
	return page
}
