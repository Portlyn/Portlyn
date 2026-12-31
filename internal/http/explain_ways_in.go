package http

import (
	"context"
	stdhttp "net/http"
	"slices"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/proxy"
)

// explainWaysIn comes after everything that holds for all visitors: first the
// certificate, then the key, the shared link and at last the sign-in.
func (s *Server) explainWaysIn(ctx context.Context, e *explanation, item *domain.Service, req explainRequest, rule string, closed bool, at time.Time) {
	policy, method, config, group := s.effectiveAccess(*item)
	if group != nil {
		e.add("service_group", "info", "Access is set in the service group "+group.Name+".")
	}
	if rule == domain.AccessRuleAuthenticate && policy.AccessMode == domain.AccessModePublic {
		policy.AccessMode = domain.AccessModeAuthenticated
	}
	link := req.SharedLink && !closed && !item.IsTerminal()
	if s.explainClientCert(ctx, e, domain.ClientCertDemand(method, config), policy, req.ClientCertificateID, link) {
		return
	}
	if req.ServiceKeyID != 0 && (policy.AccessMode != domain.AccessModePublic || method != domain.AccessMethodSession) {
		s.explainServiceKey(ctx, e, item, req, closed, at)
		return
	}
	if link {
		e.add("shared_link", "ok", "The visitor came with a shared link.")
		return
	}
	if req.SharedLink && item.IsTerminal() {
		e.add("shared_link", "info", "Shared links do not open SSH and VNC services.")
	} else if req.SharedLink {
		e.add("shared_link", "info", "Shared links do not work during a lockdown.")
	}
	s.explainLogin(ctx, e, policy, method, strings.TrimSpace(req.UserEmail))
}

func (s *Server) explainServiceKey(ctx context.Context, e *explanation, item *domain.Service, req explainRequest, closed bool, at time.Time) {
	const step, decision = "service_key", "deny_service_key"
	if item.IsTerminal() {
		e.check(step, decision, false, "", "Keys do not open SSH and VNC services.")
		return
	}
	if closed {
		e.check(step, decision, false, "", "Keys do not work during a lockdown.")
		return
	}
	keys, err := s.serviceKeys().ListByServiceID(ctx, item.ID)
	if err != nil {
		e.check(step, decision, false, "", "The key cannot be read.")
		return
	}
	index := slices.IndexFunc(keys, func(key domain.ServiceKey) bool { return key.ID == req.ServiceKeyID })
	switch {
	case index < 0:
		e.check(step, decision, false, "", "The key does not belong to the service.")
	case keys[index].Expired(at):
		e.check(step, decision, false, "", "The key has expired.")
	default:
		e.check(step, decision, proxy.KeyCovers(keys[index], []string{strings.ToUpper(firstNonEmpty(req.Method, stdhttp.MethodGet))}, firstNonEmpty(strings.TrimSpace(req.Path), "/")),
			"Key "+keys[index].Name+" is valid.", "The key is not for this path or method.")
	}
}

func (s *Server) explainLogin(ctx context.Context, e *explanation, policy domain.AccessPolicy, method, email string) {
	mode := policy.AccessMode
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
