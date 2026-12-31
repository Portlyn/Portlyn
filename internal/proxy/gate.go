package proxy

import (
	"net/http"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

// passBeforeSignIn makes the checks that hold for everybody, whatever way in
// they have: broken settings, limits, pause and maintenance, lockdown, rules and
// hours, in this order.
// Only then a key, a certificate, a shared link, a PIN, a code or an account
// counts. The explanation in the API has to follow the same order.
func (m *Manager) passBeforeSignIn(w http.ResponseWriter, r *http.Request, route *Route, path string, methods []string) (rule *compiledAccessRule, closed bool, refused string) {
	if route.Broken {
		refuse(w, r, http.StatusServiceUnavailable, "invalid_configuration", "the settings of this service are not valid", notAvailable(*route))
		return nil, false, "invalid_configuration"
	}
	if limit := m.enforceLimits(w, r, *route); limit != "" {
		return nil, false, string(limit)
	}
	if resting := m.closedFor(r, *route); resting != "" {
		refuseClosed(w, r, *route, resting)
		return nil, false, resting
	}
	if closed = m.lockdown.Closes(route.Service.StaysOpen); closed {
		route.EffectivePolicy, route.EffectiveMethod, route.EffectiveMethodConfig = AccountsOnly(route.EffectivePolicy, route.EffectiveMethod, route.EffectiveMethodConfig)
	}
	if rule, refused = m.enforceAccessRules(w, r, route, path, methods); refused != "" {
		return rule, closed, refused
	}
	if !m.enforceAccessWindows(w, r, *route) {
		return rule, closed, "access_window"
	}
	return rule, closed, ""
}

func (m *Manager) enforceAccessRules(w http.ResponseWriter, r *http.Request, route *Route, path string, methods []string) (rule *compiledAccessRule, refused string) {
	if len(route.AccessRules) == 0 {
		return nil, ""
	}
	clientIP, err := m.realClientIP(r)
	if err != nil {
		writeProxyError(w, http.StatusForbidden, "forbidden", "unable to determine client ip")
		return nil, "client_address_unknown"
	}
	rule, undecided := matchAccessRule(m.limits, route.AccessRules, ruleRequest{Addr: clientIP, Path: path, Methods: methods})
	switch {
	case undecided:
		refuse(w, r, http.StatusServiceUnavailable, "geoip_unavailable", "access rule cannot be evaluated", notAvailable(*route))
		return rule, string(limits.NoDatabase)
	case rule == nil:
		return nil, ""
	case rule.Action == domain.AccessRuleDeny:
		refuse(w, r, http.StatusForbidden, "forbidden", "access denied", visitorPage{Title: "Access denied", Text: "You are not allowed to open this page."})
		return rule, "access_rule_deny"
	case rule.Action == domain.AccessRuleAuthenticate:
		if mode := route.EffectivePolicy.AccessMode; mode == "" || mode == domain.AccessModePublic {
			route.EffectivePolicy.AccessMode = domain.AccessModeAuthenticated
		}
	}
	return rule, ""
}
