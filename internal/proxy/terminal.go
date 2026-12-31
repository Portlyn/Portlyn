package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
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
	for _, target := range service.AllTargets() {
		if service.At(target).Kind() != service.Kind() {
			return errors.New("all targets of a service need the same protocol")
		}
	}
	if !service.IsTerminal() {
		return nil
	}
	for _, target := range service.AllTargets() {
		address, err := url.Parse(strings.TrimSpace(target.URL))
		switch {
		case err != nil || address.Hostname() == "":
			return errors.New("target_url must name a host")
		case address.User != nil || address.RawQuery != "" || address.Fragment != "" || strings.Trim(address.Path, "/") != "":
			return errors.New("target_url of an SSH or VNC service is only a host and a port")
		}
	}
	if service.SpreadTargets {
		return errors.New("an SSH or VNC service uses the first target that answers, not all at once")
	}
	if normalizePath(service.Path) != "/" {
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
	switch domain.ClientCertDemand(service.AccessMethod, service.AccessMethodConfig) {
	case domain.ClientCertOnly, domain.ClientCertAccepted:
		return errors.New("a certificate does not replace the sign-in for an SSH or VNC service")
	}
	return nil
}

// withSignIn makes a terminal route ask for an account whatever its settings
// say, they can also come from a service group.
func withSignIn(route Route) Route {
	if !route.Service.IsTerminal() {
		return route
	}
	route.EffectivePolicy, route.EffectiveMethod, route.EffectiveMethodConfig = AccountsOnly(route.EffectivePolicy, route.EffectiveMethod, route.EffectiveMethodConfig)
	for i := range route.AccessRules {
		route.AccessRules[i].Action = ruleActionFor(route.Service, route.AccessRules[i].Action)
	}
	return route
}

// ruleActionFor is what a rule does at a service. None lets people into a
// machine without a sign-in, it can also come from a service group.
func ruleActionFor(service domain.Service, action string) string {
	if action == domain.AccessRuleAllow && service.IsTerminal() {
		return domain.AccessRuleAuthenticate
	}
	return action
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

// terminalStillAllowed repeats what Handler checks before a session opens, in
// the same order, with the settings and the account of now. A lockdown also ends
// sessions, people with an account may open a new one.
func (m *Manager) terminalStillAllowed(r *http.Request, opened Route, userID uint) func(context.Context, domain.Service) bool {
	var closed atomic.Bool
	closed.Store(m.lockdown.Closes(opened.Service.StaysOpen))
	return func(ctx context.Context, machine domain.Service) bool {
		r := r.Clone(ctx)
		route, ok := m.matchRoute(ctx, normalizeHost(r.Host), terminalConnPath)
		if !ok || route.Broken || route.ServiceID != opened.ServiceID || !leadsTo(route.Service, machine) {
			return false
		}
		clientIP, err := m.realClientIP(r)
		// An outage of CrowdSec must not cut sessions that are open already.
		if err != nil || m.limits.CheckRules(route.Limits, clientIP) != "" || m.limits.CheckReputation(clientIP) == limits.CrowdSec {
			return false
		}
		if m.closedFor(r, route) != "" {
			return false
		}
		if closes := m.lockdown.Closes(route.Service.StaysOpen); closed.Swap(closes) != closes && closes {
			return false
		}
		rule, undecided := matchAccessRule(m.limits, route.AccessRules, ruleRequest{Addr: clientIP, Path: terminalConnPath, Methods: requestMethods(r)})
		if undecided || rule != nil && rule.Action == domain.AccessRuleDeny {
			return false
		}
		if now := time.Now().UTC(); len(route.CompiledWindows) > 0 && !slices.ContainsFunc(route.CompiledWindows, func(window compiledAccessWindow) bool {
			return accessWindowMatches(window, now)
		}) {
			return false
		}
		if route.clientCertDemand() != "" && m.clientCertOf(r).Reason != "" {
			return false
		}
		user, groupIDs, _, ok := m.authenticateProxyRequest(r)
		if !ok || user == nil || user.ID != userID || !user.Active {
			return false
		}
		if route.EffectiveMethod == domain.AccessMethodOIDCOnly && user.AuthProvider != domain.AuthProviderOIDC {
			return false
		}
		return route.EffectivePolicy.AccessMode != domain.AccessModeRestricted || AllowedByRestrictedPolicy(user, groupIDs, route.EffectivePolicy)
	}
}
