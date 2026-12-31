package http

import (
	"context"
	stdhttp "net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/proxy"
)

type explainRequest struct {
	UserEmail string `json:"user_email"`
	ClientIP  string `json:"client_ip"`
	Time      string `json:"time"`
	Method    string `json:"method"`
	Path      string `json:"path"`
}

type explainStep struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type explainResponse struct {
	ServiceID uint          `json:"service_id"`
	Allowed   bool          `json:"allowed"`
	Decision  string        `json:"decision"`
	Steps     []explainStep `json:"steps"`
}

// explanation collects the checks in the order in which the proxy makes them.
// The first one that refuses decides.
type explanation struct {
	steps    []explainStep
	decision string
}

func (e *explanation) add(name, status, message string) {
	e.steps = append(e.steps, explainStep{Name: name, Status: status, Message: message})
}

func (e *explanation) check(name, decision string, passed bool, yes, no string) {
	if passed {
		e.add(name, "ok", yes)
		return
	}
	e.add(name, "fail", no)
	if e.decision == "" {
		e.decision = decision
	}
}

func (s *Server) handleExplainServiceAccess(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadService(w, r)
	if !ok {
		return
	}
	var req explainRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	at := time.Now().UTC()
	if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(req.Time)); err == nil {
		at = parsed.UTC()
	}
	client, _ := netip.ParseAddr(strings.TrimSpace(req.ClientIP))

	e := &explanation{}
	if !item.Enabled {
		e.check("service_enabled", "deny_paused", false, "", "Service is paused.")
	}
	deployed := "Service has never been deployed, no traffic will be served yet."
	if item.LastDeployedAt != nil {
		deployed = "Service deployed at " + item.LastDeployedAt.Format(time.RFC3339) + "."
	}
	e.check("service_deployed", "deny_not_deployed", item.LastDeployedAt != nil, deployed, deployed)

	if item.DevicesOnly {
		connected := false
		if s.tunnel != nil {
			_, connected = s.tunnel.DeviceAt(r.Context(), client)
		}
		e.check("devices_only", "deny_devices_only", connected, "Client IP belongs to a connected device.", "Only connected devices may open this service.")
	}
	s.explainNetwork(e, item, client)
	rule := explainRules(e, item, client, req.Path)
	if rule != domain.AccessRuleAllow && rule != domain.AccessRuleDeny {
		s.explainLogin(r.Context(), e, item, rule, strings.TrimSpace(req.UserEmail))
	}
	if len(item.AccessWindows) > 0 {
		open, _ := proxy.AccessWindowsOpen(item.AccessWindows, at)
		e.check("access_window", "deny_access_window", open,
			"Current time falls inside an access window.", "No access window matches the requested time.")
	}

	response := explainResponse{ServiceID: item.ID, Allowed: e.decision == "", Decision: e.decision, Steps: e.steps}
	if response.Allowed {
		response.Decision = "allowed"
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) explainNetwork(e *explanation, item *domain.Service, client netip.Addr) {
	checker := s.limits()
	rules := limits.Rules{
		Block:            limits.ParsePrefixes(slices.Concat(item.Domain.IPBlocklist, item.IPBlocklist)),
		Allow:            limits.ParsePrefixes(slices.Concat(item.Domain.IPAllowlist, item.IPAllowlist)),
		AllowedCountries: item.AllowedCountries,
		BlockedCountries: item.BlockedCountries,
		BlockedASNs:      item.BlockedASNs,
	}
	network := checker.CheckNetworks(rules, client)
	if len(rules.Block) > 0 {
		e.check("ip_blocklist", "deny_blocklist", network != limits.BlockedNetwork,
			"Client IP is not on blocklist.", "Client IP is on blocklist.")
	}
	if len(rules.Allow) > 0 && network != limits.BlockedNetwork {
		e.check("ip_allowlist", "deny_allowlist", network == "",
			"Client IP matches allowlist.", "Client IP does not match allowlist.")
	}

	if s.crowdsec != nil && s.crowdsec.Enabled() {
		switch reason := checker.CheckReputation(client); {
		case !client.IsValid() && reason != limits.CrowdSecUnavailable:
			e.add("reputation", "info", "Enter a client IP to evaluate CrowdSec.")
		case reason == limits.CrowdSecUnavailable:
			e.check("reputation", "deny_reputation_unavailable", false, "", "CrowdSec does not answer, requests are refused.")
		default:
			e.check("reputation", "deny_reputation", reason == "", "Client IP is not listed by CrowdSec.", "Client IP is listed by CrowdSec.")
		}
	}
	s.explainPlace(e, checker, rules, client)
}

func (s *Server) explainPlace(e *explanation, checker limits.Checker, rules limits.Rules, client netip.Addr) {
	place := s.geoip.Find(client)
	country := firstNonEmpty(place.Country, "unknown")
	operator := "unknown"
	if place.ASN != 0 {
		operator = strings.TrimSpace(place.Operator + " (AS" + strconv.FormatUint(uint64(place.ASN), 10) + ")")
	}
	explain := func(name string, rules limits.Rules, label, value string) {
		if !rules.NeedDatabase() {
			return
		}
		reason := checker.CheckPlace(rules, client)
		switch {
		case reason == limits.NoDatabase:
			e.check(name, "deny_country_unavailable", false, "", "No country database is loaded, requests are refused.")
		case !client.IsValid():
			e.add(name, "info", "Enter a client IP to evaluate the "+name+".")
		case place.Local:
			e.add(name, "ok", "Local addresses are not subject to this rule.")
		default:
			e.check(name, "deny_"+name, reason == "", label+" "+value+" is allowed.", label+" "+value+" is not allowed.")
		}
	}
	explain("country", limits.Rules{AllowedCountries: rules.AllowedCountries, BlockedCountries: rules.BlockedCountries}, "Country", country)
	explain("operator", limits.Rules{BlockedASNs: rules.BlockedASNs}, "Operator", operator)
}

// explainRules returns the action of the rule that matches, or nothing.
func explainRules(e *explanation, item *domain.Service, client netip.Addr, path string) string {
	if len(item.AccessRules) == 0 {
		return ""
	}
	if !client.IsValid() {
		e.add("access_rules", "info", "Enter a client IP to evaluate the access rules.")
		return ""
	}
	if path = strings.TrimSpace(path); path == "" {
		path = "/"
	}
	index, ok := proxy.FirstMatchingAccessRule(item.AccessRules, client, path)
	if !ok {
		e.add("access_rules", "info", "No access rule matches, the access mode decides.")
		return ""
	}
	rule := item.AccessRules[index-1]
	label := "Rule #" + strconv.Itoa(index)
	if rule.Name != "" {
		label += " (" + rule.Name + ")"
	}
	switch rule.Action {
	case domain.AccessRuleDeny:
		e.check("access_rules", "deny_access_rule", false, "", label+" denies the request.")
	case domain.AccessRuleAllow:
		e.add("access_rules", "ok", label+" allows the request without login.")
	default:
		e.add("access_rules", "info", label+" requires login.")
	}
	return rule.Action
}

func (s *Server) explainLogin(ctx context.Context, e *explanation, item *domain.Service, rule, email string) {
	policy, method, config, group := proxy.EffectiveAccessForService(*item)
	if group != nil {
		e.add("service_group", "info", "Access is set in the service group "+group.Name+".")
	}
	mode := policy.AccessMode
	if rule == domain.AccessRuleAuthenticate && mode == domain.AccessModePublic {
		mode = domain.AccessModeAuthenticated
	}
	switch {
	case method == domain.AccessMethodPIN:
		e.add("access_method", "info", "The visitor has to enter the PIN.")
		return
	case method == domain.AccessMethodEmailCode:
		e.add("access_method", "info", "The visitor has to enter a code sent by email.")
		return
	case mode == domain.AccessModePublic && method != domain.AccessMethodOIDCOnly:
		e.add("access_mode", "ok", "Access mode is public, no user authentication required.")
		return
	}
	e.add("access_mode", "info", "Access mode is "+mode+", user authentication required.")

	var user *domain.User
	if email != "" {
		if found, err := s.users.GetByEmail(ctx, email); err == nil {
			user = found
		}
	}
	if user == nil {
		e.check("user_resolved", "deny_unauthenticated", false, "", "Provide a user_email to evaluate authenticated access.")
		return
	}
	e.add("user_resolved", "ok", "User found: "+user.Email+" (role="+user.Role+")")
	if !user.Active {
		e.check("user_active", "deny_inactive_user", false, "", "User account is inactive.")
		return
	}
	if method == domain.AccessMethodOIDCOnly {
		e.check("single_sign_on", "deny_not_sso", domain.ProviderAccepted(config, s.auth.ConnectedProviders(ctx, user.ID)...),
			"User signs in with single sign-on.", "User does not sign in with single sign-on.")
	}
	if mode != domain.AccessModeRestricted {
		return
	}
	groupIDs, err := s.groups.ListGroupIDsForUser(ctx, user.ID)
	if err != nil {
		e.check("group_lookup", "deny_group_lookup", false, "", "Group lookup failed: "+err.Error())
		return
	}
	through := policy.AccessThrough(user, groupIDs)
	e.check("restricted_policy", "deny_restricted_policy", through != "", map[string]string{
		domain.AccessThroughRole:  "User role '" + user.Role + "' matches an allowed role.",
		domain.AccessThroughGroup: "User is in a group allowed for this service.",
		domain.AccessDirect:       "User is allowed for this service directly.",
	}[through], "Neither the role nor a group of the user is allowed, nor the user directly.")
}
