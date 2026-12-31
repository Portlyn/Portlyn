package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/webterm"
)

const (
	terminalPage     = "/terminal/"
	terminalInfoPath = "/_portlyn/terminal/info"
	terminalConnPath = "/_portlyn/terminal/connect"
)

var terminalFiles = []string{terminalPage, "/terminal", "/favicon.png", "/apple-icon.png", "/logo.svg", "/third-party-licenses.txt"}

func (m *Manager) SetTerminals(gateway *webterm.Gateway) { m.terminals = gateway }

func (m *Manager) Terminals() *webterm.Gateway {
	if m == nil {
		return nil
	}
	return m.terminals
}

// ValidateTerminal refuses settings that would open a machine to people who are
// not signed in with an account.
func ValidateTerminal(service domain.Service) error {
	if !service.IsTerminal() {
		return nil
	}
	target, err := url.Parse(strings.TrimSpace(service.TargetURL))
	switch {
	case err != nil || target.Hostname() == "":
		return errors.New("target_url must name a host")
	case target.User != nil || target.RawQuery != "" || target.Fragment != "" || strings.Trim(target.Path, "/") != "":
		return errors.New("target_url of an SSH or VNC service is only a host and a port")
	case normalizePath(service.Path) != "/":
		return errors.New("an SSH or VNC service needs a host name of its own, without a path")
	}
	for _, rule := range service.AccessRules {
		if rule.Action == domain.AccessRuleAllow {
			return errors.New("an SSH or VNC service always needs a sign-in, remove the rules that skip it")
		}
	}
	if service.UseGroupPolicy {
		return nil
	}
	policy := normalizedPolicy(domain.AccessPolicy{AccessMode: service.AccessMode}, service.AuthPolicy)
	if policy.AccessMode == "" || policy.AccessMode == domain.AccessModePublic {
		return errors.New("an SSH or VNC service cannot be public")
	}
	switch service.AccessMethod {
	case domain.AccessMethodPIN, domain.AccessMethodEmailCode:
		return errors.New("an SSH or VNC service needs a sign-in with an account")
	}
	return nil
}

// withSignIn makes a terminal route ask for an account whatever its settings
// say, they can also come from a service group.
func withSignIn(route Route) Route {
	if !route.Service.IsTerminal() {
		return route
	}
	if route.EffectiveMethod != domain.AccessMethodOIDCOnly {
		route.EffectiveMethod = domain.AccessMethodSession
	}
	if route.EffectivePolicy.AccessMode != domain.AccessModeRestricted {
		route.EffectivePolicy.AccessMode = domain.AccessModeAuthenticated
	}
	for i := range route.AccessRules {
		if route.AccessRules[i].Action == domain.AccessRuleAllow {
			route.AccessRules[i].Action = domain.AccessRuleAuthenticate
		}
	}
	return route
}

func (m *Manager) serveTerminal(w http.ResponseWriter, r *http.Request, route Route, user *domain.User) {
	if user == nil || m.isPortlynAuthorization(r.Header.Get("Authorization")) {
		writeProxyError(w, http.StatusUnauthorized, "unauthorized", "sign in with the browser")
		return
	}
	path := r.URL.Path
	if path == terminalConnPath && m.terminals != nil {
		m.terminals.Serve(w, r, webterm.Visit{
			Service:    route.Service,
			User:       *user,
			RemoteAddr: m.authoritativeClientIP(r),
			Allowed:    m.terminalStillAllowed(r, route, user.ID),
		})
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	switch {
	case path == "/":
		http.Redirect(w, r, terminalPage, http.StatusFound)
	case path == terminalInfoPath:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": route.ServiceID, "name": route.ServiceName, "kind": route.Service.Kind()})
	case m.adminUI != nil && (slices.Contains(terminalFiles, path) || strings.HasPrefix(path, "/_next/static/")):
		m.stripPortlynCredentials(r)
		m.adminUI.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

// terminalStillAllowed repeats what Handler checks before a session opens, with
// the settings and the account of now.
func (m *Manager) terminalStillAllowed(r *http.Request, opened Route, userID uint) func(context.Context) bool {
	return func(ctx context.Context) bool {
		r := r.Clone(ctx)
		route, ok := m.matchRoute(ctx, normalizeHost(r.Host), terminalConnPath)
		if !ok || route.Broken || route.ServiceID != opened.ServiceID || !sameTarget(route.Service, opened.Service) {
			return false
		}
		clientIP, err := m.realClientIP(r)
		// An outage of CrowdSec must not cut sessions that are open already.
		if err != nil || m.limits.CheckRules(route.limits(), clientIP) != "" || m.limits.CheckReputation(clientIP) == limits.CrowdSec {
			return false
		}
		if rule := matchAccessRule(route.AccessRules, clientIP, terminalConnPath); rule != nil && rule.Action == domain.AccessRuleDeny {
			return false
		}
		user, groupIDs, _, ok := m.authenticateProxyRequest(r)
		if !ok || user == nil || user.ID != userID || !user.Active {
			return false
		}
		if route.EffectiveMethod == domain.AccessMethodOIDCOnly && user.AuthProvider != domain.AuthProviderOIDC {
			return false
		}
		if route.EffectivePolicy.AccessMode == domain.AccessModeRestricted && !AllowedByRestrictedPolicy(user, groupIDs, route.EffectivePolicy) {
			return false
		}
		now := time.Now().UTC()
		return len(route.CompiledWindows) == 0 || slices.ContainsFunc(route.CompiledWindows, func(window compiledAccessWindow) bool {
			return accessWindowMatches(window, now)
		})
	}
}

func sameTarget(a, b domain.Service) bool {
	sameNode := (a.NodeID == nil && b.NodeID == nil) || (a.NodeID != nil && b.NodeID != nil && *a.NodeID == *b.NodeID)
	return a.TargetURL == b.TargetURL && sameNode
}

// TerminalDialer connects to SSH and VNC targets. A service on a node is only
// reached through that node, never from the hub's own network.
func (m *Manager) TerminalDialer(blockPrivate bool) func(context.Context, domain.Service) (net.Conn, error) {
	control := makeDialControl(blockPrivate)
	local := &net.Dialer{Control: func(network, address string, conn syscall.RawConn) error {
		if control(network, address, conn) != nil {
			return webterm.Blocked
		}
		return nil
	}}
	return func(ctx context.Context, service domain.Service) (net.Conn, error) {
		target, err := url.Parse(strings.TrimSpace(service.TargetURL))
		if err != nil {
			return nil, err
		}
		if service.NodeID == nil {
			return local.DialContext(ctx, "tcp", net.JoinHostPort(target.Hostname(), domain.TargetPort(target)))
		}
		nodeTarget, ok := domain.ResolveNodeTarget(service, service.TargetURL)
		if !ok || m.tunnelDialer == nil || !m.tunnelDialer.Started() {
			return nil, webterm.NodeOffline
		}
		if target, err = url.Parse(nodeTarget.URL); err != nil {
			return nil, err
		}
		return m.tunnelDialer.DialContext(ctx, "tcp", target.Host)
	}
}
