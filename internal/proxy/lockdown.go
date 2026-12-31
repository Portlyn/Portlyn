package proxy

import (
	"net/http"
	"strings"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
)

// AccessDuringLockdown leaves only people with an account. A PIN and a code by
// email open a service for people Portlyn does not know.
func AccessDuringLockdown(policy domain.AccessPolicy, method string) (domain.AccessPolicy, string) {
	if mode := strings.TrimSpace(policy.AccessMode); mode == "" || mode == domain.AccessModePublic {
		policy.AccessMode = domain.AccessModeAuthenticated
	}
	if method != domain.AccessMethodOIDCOnly {
		method = domain.AccessMethodSession
	}
	return policy, method
}

// markUnknownClient tells the own API that the sender names somebody else as
// the client but is not trusted to do so. The address is then the one of a proxy
// in between, which many strangers share.
func (m *Manager) markUnknownClient(r *http.Request) {
	if forwardingHeader(r) != "" && !m.requestFromTrustedProxy(r) {
		r.Header.Set(clientcert.UnknownClientHeader, "1")
	}
}
