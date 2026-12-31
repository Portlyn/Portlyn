package proxy

import (
	"net/http"
	"net/netip"
	"slices"
	"time"

	"portlyn/internal/access"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

const (
	refusedBroken   = "invalid_configuration"
	refusedDevices  = "devices_only"
	refusedAddress  = "client_address_unknown"
	refusedRule     = "access_rule_deny"
	refusedByHours  = "access_window"
	refusedLockdown = "lockdown"
)

// verdict is what holds for a visitor before anybody asks who it is.
type verdict struct {
	Terms   access.Terms
	Client  netip.Addr
	Rule    *compiledAccessRule
	Closed  bool
	Refused string
}

// judge makes the checks that hold for everybody, whatever way in they have:
// broken settings, devices only, limits, pause and maintenance, lockdown, rules
// and hours, in this order. The explanation in the API has to follow it.
func (m *Manager) judge(r *http.Request, route Route, path string, methods []string) verdict {
	return m.judgeWith(m.limits.Check, r, route, path, methods)
}

// judgeOpen is for sessions that are open already. An outage of CrowdSec must
// not cut them.
func (m *Manager) judgeOpen(r *http.Request, route Route, path string, methods []string) verdict {
	return m.judgeWith(func(rules limits.Rules, client netip.Addr) limits.Reason {
		if reason := m.limits.CheckRules(rules, client); reason != "" {
			return reason
		}
		if m.limits.CheckReputation(client) == limits.CrowdSec {
			return limits.CrowdSec
		}
		return ""
	}, r, route, path, methods)
}

func (m *Manager) judgeWith(check func(limits.Rules, netip.Addr) limits.Reason, r *http.Request, route Route, path string, methods []string) (v verdict) {
	v.Terms = route.Terms
	if route.Broken {
		v.Refused = refusedBroken
		return v
	}
	if device, _ := deviceOf(r); route.Service.DevicesOnly && device == nil {
		v.Refused = refusedDevices
		return v
	}
	client, err := m.realClientIP(r)
	if err != nil {
		v.Refused = refusedAddress
		return v
	}
	v.Client = client
	if limit := check(route.Limits, client); limit != "" {
		v.Refused = string(limit)
		return v
	}
	if v.Refused = m.closedFor(route, client); v.Refused != "" {
		return v
	}
	if v.Closed = m.lockdown.Closes(route.Service.StaysOpen); v.Closed {
		v.Terms = v.Terms.ForAccounts()
	}
	rule, undecided := matchAccessRule(m.limits, route.AccessRules, ruleRequest{Addr: client, Path: path, Methods: methods})
	v.Rule = rule
	switch {
	case undecided:
		v.Refused = string(limits.NoDatabase)
		return v
	case rule != nil && rule.Action == domain.AccessRuleDeny:
		v.Refused = refusedRule
		return v
	case rule != nil:
		v.Terms = v.Terms.WithRule(rule.Action)
	}
	now := time.Now().UTC()
	if len(route.CompiledWindows) > 0 && !slices.ContainsFunc(route.CompiledWindows, func(window compiledAccessWindow) bool { return accessWindowMatches(window, now) }) {
		v.Refused = refusedByHours
	}
	return v
}

// passBeforeSignIn answers the request when the verdict is against it. Otherwise
// the route has the terms that hold for this visitor.
func (m *Manager) passBeforeSignIn(w http.ResponseWriter, r *http.Request, route *Route, path string, methods []string) verdict {
	v := m.judge(r, *route, path, methods)
	route.Terms = v.Terms
	switch v.Refused {
	case "":
	case refusedBroken:
		refuse(w, r, http.StatusServiceUnavailable, "invalid_configuration", "the settings of this service are not valid", notAvailable(*route))
	case refusedDevices:
		refuse(w, r, http.StatusForbidden, "devices_only", "this service is only open to connected devices", onlyFromDevices(*route))
	case refusedAddress:
		writeProxyError(w, http.StatusForbidden, "forbidden", "unable to determine client ip")
	case closedPaused, closedMaintenance:
		refuseClosed(w, r, *route, v.Refused)
	case refusedRule:
		refuse(w, r, http.StatusForbidden, "forbidden", "access denied", visitorPage{Title: say("page.denied"), Text: say("page.deniedText")})
	case refusedByHours:
		refuse(w, r, http.StatusForbidden, "outside_access_window", "service is outside its configured access window", closedPage(*route, time.Now().UTC()))
	case string(limits.CrowdSecUnavailable):
		refuse(w, r, http.StatusServiceUnavailable, "reputation_unavailable", "reputation cannot be evaluated", notAvailable(*route))
	case string(limits.NoDatabase):
		message := "geo restriction cannot be evaluated"
		if v.Rule != nil {
			message = "access rule cannot be evaluated"
		}
		refuse(w, r, http.StatusServiceUnavailable, "geoip_unavailable", message, notAvailable(*route))
	default:
		if v.Refused == string(limits.CrowdSec) && m.metrics != nil {
			m.metrics.ObserveReputationBlock()
		}
		refuse(w, r, http.StatusForbidden, "forbidden", "client address is refused: "+v.Refused, notFromHere(*route, v.Client.String()))
	}
	return v
}
