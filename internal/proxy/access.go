package proxy

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

func (m *Manager) grantStillHolds(grant auth.RouteGrant, route Route) bool {
	method := route.Terms.Method
	if grant.Method != method {
		return false
	}
	if method == domain.AccessMethodEmailCode {
		return routeEmailAllowed(grant.Email, route.Terms.Config)
	}
	pinHash, _ := route.Terms.Config["pin_hash"].(string)
	return pinHash != "" && grant.PINFingerprint == m.auth.PINFingerprint(pinHash)
}

func routeEmailAllowed(email string, config domain.JSONObject) bool {
	normalized := strings.ToLower(strings.TrimSpace(email))
	allowedEmails := make([]string, 0)
	switch raw := config["allowed_emails"].(type) {
	case []any:
		for _, entry := range raw {
			if s, ok := entry.(string); ok {
				allowedEmails = append(allowedEmails, strings.ToLower(strings.TrimSpace(s)))
			}
		}
	case []string:
		for _, entry := range raw {
			allowedEmails = append(allowedEmails, strings.ToLower(strings.TrimSpace(entry)))
		}
	}
	if len(allowedEmails) > 0 {
		for _, allowed := range allowedEmails {
			if allowed != "" && allowed == normalized {
				return true
			}
		}
		return false
	}
	if raw, ok := config["allowed_email_domain"].(string); ok {
		allowed := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "@")
		if allowed == "" {
			return true
		}
		parts := strings.Split(normalized, "@")
		return len(parts) == 2 && parts[1] == allowed
	}
	return true
}

// askToSignIn sends people to the sign-in page. Scripts and apps cannot use one,
// they get the status instead. It tells whether it sent somebody there.
func (m *Manager) askToSignIn(w http.ResponseWriter, r *http.Request, route Route, status int) bool {
	if status == http.StatusServiceUnavailable {
		refuse(w, r, status, "database_unavailable", "accounts cannot be checked right now", notAnswering(route))
		return false
	}
	if !wantsHTML(r) {
		// Many clients only send a password after they were asked. A browser would
		// ask the user for it whenever a page loads something in the background.
		if status == http.StatusUnauthorized && !fromBrowser(r) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Portlyn"`)
		}
		writeProxyError(w, status, statusCode(status), statusMessage(status))
		return false
	}
	if !domain.LoginAllowedOnHost(route.Service, normalizeHost(r.Host)) {
		writeVisitorPage(w, r, http.StatusForbidden, visitorPage{Title: say("page.noSignIn")})
		return false
	}
	location := m.auth.BuildRouteLoginURL(r.Context(), route.ServiceID, m.requestURL(r))
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
	return true
}

// fromBrowser also looks at the name, over plain HTTP browsers leave out Sec-Fetch.
func fromBrowser(r *http.Request) bool {
	return r.Header.Get("Sec-Fetch-Mode") != "" || strings.HasPrefix(r.UserAgent(), "Mozilla/")
}

func (m *Manager) redirectToRouteForbidden(w http.ResponseWriter, r *http.Request, route Route) {
	location := m.auth.BuildRouteForbiddenURL(r.Context(), route.ServiceID, m.requestURL(r))
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

func accessWindowMatches(window compiledAccessWindow, now time.Time) bool {
	local := now.In(window.Location)
	minutes := local.Hour()*60 + local.Minute()
	opensOn := func(day time.Weekday) bool {
		_, ok := window.Weekdays[day]
		return ok || len(window.Weekdays) == 0
	}
	if window.EndMinutes > window.StartMinutes {
		return opensOn(local.Weekday()) && minutes >= window.StartMinutes && minutes <= window.EndMinutes
	}
	// Past midnight the evening before counts. The same start and end is a full day.
	return opensOn(local.Weekday()) && minutes >= window.StartMinutes ||
		opensOn(local.AddDate(0, 0, -1).Weekday()) && minutes <= window.EndMinutes
}

// AccessWindowsOpen tells whether a service with these hours is open.
func AccessWindowsOpen(windows []domain.AccessWindow, at time.Time) (bool, error) {
	compiled, err := compileAccessWindows(windows)
	if err != nil || len(compiled) == 0 {
		return err == nil, err
	}
	return slices.ContainsFunc(compiled, func(window compiledAccessWindow) bool { return accessWindowMatches(window, at) }), nil
}

// ValidateService finds settings that the proxy could not work with.
func ValidateService(service domain.Service) error {
	if err := checkAddressLists(service.IPAllowlist, service.IPBlocklist); err != nil {
		return err
	}
	if _, err := compileAccessWindows(service.AccessWindows); err != nil {
		return fmt.Errorf("hours: %w", err)
	}
	if _, err := compileAccessRules(service.AccessRules); err != nil {
		return fmt.Errorf("access rules: %w", err)
	}
	return validateDelivery(service)
}

func parseClientIP(remoteAddr string) (netip.Addr, error) {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return netip.ParseAddr(host)
	}
	return netip.ParseAddr(remoteAddr)
}

func (m *Manager) authoritativeClientIP(r *http.Request) string {
	addr, err := m.realClientIP(r)
	if err != nil || !addr.IsValid() {
		return ""
	}
	return addr.String()
}

func (m *Manager) realClientIP(r *http.Request) (netip.Addr, error) {
	if addr, ok := m.forwardedClientIP(r); ok {
		return addr, nil
	}
	return parseClientIP(r.RemoteAddr)
}

func (m *Manager) forwardedClientIP(r *http.Request) (netip.Addr, bool) {
	if !m.requestFromTrustedProxy(r) {
		return netip.Addr{}, false
	}
	// HAProxy adds a line of its own after the one the visitor sent.
	chain := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	if addr, ok := clientIPFromForwardedChain(chain, m.trustedProxyCIDRs); ok {
		return addr, true
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-Ip")))
	return addr, err == nil
}

// adminClientIP is empty when a front proxy does not say who is behind it, or
// says it is this machine. The emergency sign-in opens for loopback, so the API
// must be able to tell a local request from an unknown one.
func (m *Manager) adminClientIP(r *http.Request) string {
	addr, known := m.forwardedClientIP(r)
	if known && !addr.Unmap().IsLoopback() {
		return addr.String()
	}
	if known || (m.requestFromTrustedProxy(r) && (forwardingHeader(r) != "" || r.Header.Get("X-Forwarded-Proto") != "")) {
		return ""
	}
	return m.authoritativeClientIP(r)
}
