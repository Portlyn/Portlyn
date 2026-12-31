package proxy

import (
	"net/http"
	"strconv"
	"strings"

	"portlyn/internal/auth"
)

const sharedLinkMethod = "magic_link"

func (m *Manager) handleMagicLink(w http.ResponseWriter, r *http.Request) bool {
	path := normalizePath(r.URL.Path)
	const prefix = "/_portlyn/magic/"
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	token := strings.TrimPrefix(path, prefix)
	if idx := strings.Index(token, "/"); idx >= 0 {
		token = token[:idx]
	}
	token = strings.TrimSpace(token)
	if token == "" {
		writeProxyError(w, http.StatusBadRequest, "invalid_token", "missing magic link token")
		return true
	}
	host := normalizeHost(r.Host)
	route, ok := m.sharedRoute(r, host)
	if !ok {
		writeProxyError(w, http.StatusNotFound, "route_not_found", "no service matches this host")
		return true
	}
	if m.lockdown.Closes(route.Service.StaysOpen) {
		refuse(w, r, http.StatusForbidden, "lockdown", "shared links do not work during a lockdown",
			visitorPage{Title: "This link does not work right now", Text: "Try again later.", Retry: true})
		return true
	}
	remoteAddr := r.RemoteAddr
	if ip, err := m.realClientIP(r); err == nil {
		remoteAddr = ip.String()
	}
	// Messengers load links for a preview, so only the button uses the link up.
	open := m.auth.CheckMagicLink
	if r.Method == http.MethodPost {
		open = m.auth.ConsumeMagicLink
	}
	if err := open(r.Context(), route.ServiceID, token, remoteAddr); err != nil {
		refuse(w, r, http.StatusForbidden, "invalid_magic_link", "magic link is invalid or expired",
			visitorPage{Title: "This link no longer works", Text: "Ask the person who sent it for a new one."})
		return true
	}
	if r.Method != http.MethodPost {
		writeVisitorPage(w, http.StatusOK, visitorPage{Title: route.ServiceName + " was shared with you", Text: host, Submit: "Open"})
		return true
	}
	if err := m.auth.SetRouteAccessCookie(w, auth.RouteGrant{ServiceID: route.ServiceID, Method: sharedLinkMethod}); err != nil {
		writeProxyError(w, http.StatusInternalServerError, "cookie_error", "could not establish route access")
		return true
	}
	http.Redirect(w, r, safeRedirectPath(route.Path), http.StatusSeeOther)
	return true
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
	if m.auth == nil {
		return false
	}
	claims, err := m.auth.RouteAccessCookieClaims(r, route.ServiceID)
	return err == nil && claims != nil && claims.Method == sharedLinkMethod
}
