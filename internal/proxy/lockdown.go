package proxy

import (
	"net/http"

	"portlyn/internal/clientcert"
)

// markUnknownClient tells the own API that the sender names somebody else as
// the client but is not trusted to do so. The address is then the one of a proxy
// in between, which many strangers share.
func (m *Manager) markUnknownClient(r *http.Request) {
	if forwardingHeader(r) != "" && !m.requestFromTrustedProxy(r) {
		r.Header.Set(clientcert.UnknownClientHeader, "1")
	}
}
