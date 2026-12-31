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
	"portlyn/internal/geoip"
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
	blocked := slices.Concat(item.Domain.IPBlocklist, item.IPBlocklist)
	allowed := slices.Concat(item.Domain.IPAllowlist, item.IPAllowlist)
	if len(blocked) > 0 {
		e.check("ip_blocklist", "deny_blocklist", !client.IsValid() || !matchesCIDRList(client, blocked),
			"Client IP is not on blocklist.", "Client IP is on blocklist.")
	}
	if len(allowed) > 0 {
		e.check("ip_allowlist", "deny_allowlist", client.IsValid() && matchesCIDRList(client, allowed),
			"Client IP matches allowlist.", "Client IP does not match allowlist.")
	}

	if s.crowdsec != nil && s.crowdsec.Enabled() {
		switch {
		case !s.crowdsec.Healthy():
			e.check("reputation", "deny_reputation_unavailable", s.cfg.CrowdSecFailOpen,
				"CrowdSec does not answer, requests pass.", "CrowdSec does not answer, requests are refused.")
		case !client.IsValid():
			e.add("reputation", "info", "Enter a client IP to evaluate CrowdSec.")
		default:
			listed, reason := s.crowdsec.IsBlocked(client.AsSlice())
			e.check("reputation", "deny_reputation", !listed, "Client IP is not listed by CrowdSec.", "Client IP is listed by CrowdSec: "+reason+".")
		}
	}

	if len(item.AllowedCountries) == 0 && len(item.BlockedCountries) == 0 {
		return
	}
	switch {
	case s.geoip == nil || !s.geoip.Available():
		e.check("country", "deny_country_unavailable", s.cfg.GeoIPFailOpen,
			"No country database is loaded, requests pass.", "No country database is loaded, requests are refused.")
	case !client.IsValid():
		e.add("country", "info", "Enter a client IP to evaluate the country.")
	default:
		country := s.geoip.CountryISO(client.AsSlice())
		passed, _ := geoip.CountryAllowed(country, item.AllowedCountries, item.BlockedCountries)
		if country == "" {
			country = "unknown"
		}
		e.check("country", "deny_country", passed, "Country "+country+" is allowed.", "Country "+country+" is not allowed.")
	}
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
	policy, method, _, group := proxy.EffectiveAccessForService(*item)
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
		e.check("single_sign_on", "deny_not_sso", user.AuthProvider == domain.AuthProviderOIDC,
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
	if slices.Contains(policy.AllowedRoles, user.Role) {
		e.add("restricted_policy", "ok", "User role '"+user.Role+"' matches an allowed role.")
		return
	}
	inGroup := slices.ContainsFunc(policy.AllowedGroups, func(id uint) bool { return slices.Contains(groupIDs, id) })
	e.check("restricted_policy", "deny_restricted_policy", inGroup, "User is in a group allowed for this service.", "Neither the role nor a group of the user is allowed.")
}
