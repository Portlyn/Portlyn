package proxy

import (
	"net/http"
	"net/url"
	"strings"
)

func (m *Manager) handleRouteAccessBridge(w http.ResponseWriter, r *http.Request) bool {
	if normalizePath(r.URL.Path) != "/_portlyn/route-access" {
		return false
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		refuse(w, r, http.StatusBadRequest, "invalid_token", "missing route access bridge token", expiredBridge(r))
		return true
	}
	claims, err := m.auth.ParseRouteAccessBridgeToken(token)
	if err != nil {
		refuse(w, r, http.StatusUnauthorized, "invalid_token", "invalid route access bridge token", expiredBridge(r))
		return true
	}
	if normalizeHost(claims.Host) != normalizeHost(r.Host) {
		refuse(w, r, http.StatusForbidden, "forbidden", "route access bridge host mismatch", expiredBridge(r))
		return true
	}
	if !m.auth.ConsumeBridgeToken(r.Context(), claims.ID) {
		refuse(w, r, http.StatusUnauthorized, "invalid_token", "route access bridge token already used", expiredBridge(r))
		return true
	}
	if err := m.auth.StartVisit(r.Context(), w, claims.RouteGrant, m.visitor(r)); err != nil {
		writeProxyError(w, http.StatusInternalServerError, "cookie_error", "could not establish route access")
		return true
	}
	redirectToReturnPath(w, r, claims.ReturnTo)
	return true
}

func redirectToReturnPath(w http.ResponseWriter, r *http.Request, returnTo string) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Location", returnPath(returnTo, r.Host))
	w.WriteHeader(http.StatusFound)
}

// returnPath drops the host, so the redirect cannot leave the one it is sent from.
func returnPath(returnTo, host string) string {
	parsed, err := url.Parse(strings.TrimSpace(returnTo))
	if err != nil || parsed.Opaque != "" || (parsed.Host != "" && normalizeHost(parsed.Host) != normalizeHost(host)) {
		return "/"
	}
	target := "/" + strings.TrimLeft(parsed.EscapedPath(), "/")
	if parsed.RawQuery != "" {
		target += "?" + parsed.RawQuery
	}
	if fragment := parsed.EscapedFragment(); fragment != "" {
		target += "#" + fragment
	}
	return target
}
