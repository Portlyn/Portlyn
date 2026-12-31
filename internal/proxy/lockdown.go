package proxy

import (
	"net/http"
	"strings"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
)

// AccountsOnly is what is left of the access to a service during a lockdown, and
// always for SSH and VNC: only people with an account. A PIN and a code by
// email open a service for people Portlyn does not know. The certificate of a
// device does not replace the sign-in either, but stays necessary where it was.
func AccountsOnly(policy domain.AccessPolicy, method string, config domain.JSONObject) (domain.AccessPolicy, string, domain.JSONObject) {
	config = cloneJSONObject(config)
	switch domain.ClientCertDemand(method, config) {
	case domain.ClientCertAccepted:
		delete(config, domain.ClientCertKey)
	case domain.ClientCertOnly:
		config[domain.ClientCertKey] = domain.ClientCertRequired
	}

	if mode := strings.TrimSpace(policy.AccessMode); mode == "" || mode == domain.AccessModePublic {
		policy.AccessMode = domain.AccessModeAuthenticated
	}
	if method != domain.AccessMethodOIDCOnly {
		method = domain.AccessMethodSession
	}
	return policy, method, config
}

// markUnknownClient tells the own API that the sender names somebody else as
// the client but is not trusted to do so. The address is then the one of a proxy
// in between, which many strangers share.
func (m *Manager) markUnknownClient(r *http.Request) {
	if forwardingHeader(r) != "" && !m.requestFromTrustedProxy(r) {
		r.Header.Set(clientcert.UnknownClientHeader, "1")
	}
}
