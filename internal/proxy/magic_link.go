package proxy

import (
	"net/http"
	"strconv"
	"strings"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

// handleMagicLink also returns why a check that holds for everybody refused.
func (m *Manager) handleMagicLink(w http.ResponseWriter, r *http.Request) (handled bool, refused string) {
	path := normalizePath(r.URL.Path)
	const prefix = "/_portlyn/magic/"
	if !strings.HasPrefix(path, prefix) {
		return false, ""
	}
	token := strings.TrimPrefix(path, prefix)
	if idx := strings.Index(token, "/"); idx >= 0 {
		token = token[:idx]
	}
	token = strings.TrimSpace(token)
	if token == "" {
		writeProxyError(w, http.StatusBadRequest, "invalid_token", "missing magic link token")
		return true, ""
	}
	// The token opens the service for as long as the link lasts, keep it out of the log.
	r.URL.Path = prefix
	host := normalizeHost(r.Host)
	route, ok := m.sharedRoute(r, host)
	if !ok {
		writeProxyError(w, http.StatusNotFound, "route_not_found", "no service matches this host")
		return true, ""
	}
	// The button sends a POST, but asks for the page itself.
	_, closed, refused := m.passBeforeSignIn(w, r, &route, normalizePath(route.Path), []string{http.MethodGet})
	if refused != "" {
		return true, refused
	}
	if closed {
		refuse(w, r, http.StatusForbidden, "lockdown", "shared links do not work during a lockdown",
			visitorPage{Title: "This link does not work right now", Text: "Try again later.", Retry: true})
		return true, "lockdown"
	}
	if route.clientCertDemand() == domain.ClientCertRequired {
		if _, refused := m.checkClientCert(w, &r, route); refused != "" {
			return true, refused
		}
	}
	if claims, err := m.auth.RouteAccessCookieClaims(r, route.ServiceID); err == nil && m.auth.CameWithLink(r.Context(), claims, token) {
		http.Redirect(w, r, safeRedirectPath(route.Path), http.StatusSeeOther)
		return true, ""
	}
	// Messengers load links for a preview, so only the button uses the link up.
	opens := r.Method == http.MethodPost
	var err error
	switch {
	case route.Service.IsTerminal():
		err = auth.ErrInvalidToken
	case opens:
		err = m.auth.OpenMagicLink(r.Context(), w, route.ServiceID, token, m.visitor(r))
	default:
		err = m.auth.CheckMagicLink(r.Context(), route.ServiceID, token)
	}
	if err != nil {
		refuse(w, r, http.StatusForbidden, "invalid_magic_link", "magic link is invalid or expired",
			visitorPage{Title: "This link no longer works", Text: "Ask the person who sent it for a new one."})
		return true, ""
	}
	if !opens {
		writeVisitorPage(w, r, http.StatusOK, visitorPage{Title: route.ServiceName + " was shared with you", Text: host, Submit: "Open"})
		return true, ""
	}
	http.Redirect(w, r, safeRedirectPath(route.Path), http.StatusSeeOther)
	return true, ""
}

func safeRedirectPath(value string) string {
	path := strings.TrimSpace(value)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.HasPrefix(path, `/\`) {
		return "/"
	}
	return path
}

// sharedRoute finds the service a link was made for. Several can share a host
// under different paths.
func (m *Manager) sharedRoute(r *http.Request, host string) (Route, bool) {
	if id, err := strconv.ParseUint(r.URL.Query().Get("service"), 10, strconv.IntSize); err == nil {
		routes, err := m.resolveRoutesForHost(r.Context(), host)
		if err != nil {
			return Route{}, false
		}
		for _, route := range routes {
			if route.ServiceID == uint(id) {
				return route, true
			}
		}
	}
	return m.matchRoute(r.Context(), host, "/")
}

// openedBySharedLink holds for any way a service asks people to sign in. Blocked
// networks, rules that refuse and access windows still apply.
func (m *Manager) openedBySharedLink(r *http.Request, route Route) bool {
	if m.auth == nil || route.Service.IsTerminal() {
		return false
	}
	claims, err := m.auth.RouteAccessCookieClaims(r, route.ServiceID)
	return err == nil && claims.Method == domain.LoginTokenScopeMagicLink && m.auth.VisitLasts(r.Context(), claims, m.visitor(r))
}
