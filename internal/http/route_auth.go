package http

import (
	"errors"
	"fmt"
	stdhttp "net/http"
	"net/url"
	"strings"

	"portlyn/internal/access"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

type routeAuthServiceResponse struct {
	ID                    uint                 `json:"id"`
	Name                  string               `json:"name"`
	DomainName            string               `json:"domain_name"`
	Path                  string               `json:"path"`
	AccessMode            string               `json:"access_mode"`
	AccessMethod          string               `json:"access_method"`
	AccessMethodConfig    domain.JSONObject    `json:"access_method_config"`
	AccessMessage         string               `json:"access_message"`
	InheritedFromGroup    *routeAuthGroupBrief `json:"inherited_from_group,omitempty"`
	ServiceOverridesGroup bool                 `json:"service_overrides_group"`
	// Providers is only set for services that take nothing but single sign-on.
	Providers []auth.OfferedProvider `json:"providers,omitempty"`
}

type routeAuthGroupBrief struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
}

func (s *Server) handleGetRouteAuthService(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if !s.enforceNodeRateLimit(w, r, "route_auth_service_lookup", routeAuthServiceLookupRateLimit, s.cfg.AuthRateLimit.Window) {
		return
	}
	service, ok := s.loadService(w, r)
	if !ok {
		return
	}
	response := s.buildRouteAuthServiceResponse(*service)
	if terms, _ := s.termsNow(*service); terms.Method == domain.AccessMethodOIDCOnly {
		response.Providers = s.auth.OfferedProviders(r.Context(), terms.Config)
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

const routeAuthServiceLookupRateLimit = 60

func (s *Server) handleCreateSessionBridgeToken(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req sessionBridgeTokenRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	user, ok := auth.UserFromContext(r.Context())
	if !ok || user == nil {
		writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing session")
		return
	}
	if auth.IsAPITokenAuth(r.Context()) {
		writeError(w, stdhttp.StatusForbidden, "forbidden", "session bridge requires a browser session")
		return
	}
	host := normalizeBridgeHost(req.Host)
	if host == "" {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "invalid bridge host")
		return
	}
	groupIDs, _ := auth.GroupIDsFromContext(r.Context())
	session, _ := auth.SessionFromContext(r.Context())
	allowed, refusedBy, err := s.sessionBridgeHostAllowed(r, user, groupIDs, access.ProvidersOf(session), host)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if !allowed {
		if refusedBy != nil {
			s.logRefusedSignIn(r, user, *refusedBy, host)
		}
		writeError(w, stdhttp.StatusForbidden, "forbidden", "bridge host is not a service you can access")
		return
	}
	bridgeToken, err := s.auth.IssueSessionBridgeToken(user, session, host)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidToken) {
			writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing session")
			return
		}
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"token": bridgeToken})
}

// sessionBridgeHostAllowed also names the service that does not let the user in.
func (s *Server) sessionBridgeHostAllowed(r *stdhttp.Request, user *domain.User, groupIDs, providers []uint, host string) (bool, *domain.Service, error) {
	if adminHost := normalizeBridgeHost(s.dashboardURL()); adminHost != "" && adminHost == host {
		return false, nil, nil
	}
	services, err := s.services.List(r.Context())
	if err != nil {
		return false, nil, err
	}
	candidates := make([]domain.Service, 0, 1)
	exact := false
	for _, item := range services {
		serviceHost := strings.ToLower(domain.ServiceHost(item))
		if !item.Enabled || !domain.HostMatches(serviceHost, host) {
			continue
		}
		if serviceHost == host && !exact {
			candidates = candidates[:0]
			exact = true
		}
		if exact && serviceHost != host {
			continue
		}
		candidates = append(candidates, item)
	}
	var refusedBy *domain.Service
	for _, item := range candidates {
		if !domain.LoginAllowedOnHost(item, host) {
			continue
		}
		terms, _ := s.termsNow(item)
		if terms.Method != domain.AccessMethodSession && terms.Method != domain.AccessMethodOIDCOnly {
			continue
		}
		if !terms.AsksToSignIn() && !hasRule(item, domain.AccessRuleAuthenticate) {
			continue
		}
		if accessThrough(user, groupIDs, providers, terms) != "" {
			return true, nil, nil
		}
		if refusedBy == nil {
			refusedBy = &item
		}
	}
	return false, refusedBy, nil
}

func (s *Server) handleRoutePIN(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req routePINRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}

	service, err := s.services.GetByID(r.Context(), req.ServiceID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	terms, _ := s.termsNow(*service)
	if terms.Method != domain.AccessMethodPIN {
		writeError(w, stdhttp.StatusBadRequest, "invalid_access_method", "service is not protected by a route pin")
		return
	}

	pinHash := strings.TrimSpace(stringValueFromAny(terms.Config["pin_hash"]))
	if pinHash == "" {
		writeError(w, stdhttp.StatusConflict, "pin_not_configured", "route pin is not configured")
		return
	}
	if !s.enforceNodeRateLimit(w, r, fmt.Sprintf("route_pin:%d", service.ID), s.cfg.AuthRateLimit.LoginAttempts, s.cfg.AuthRateLimit.Window) {
		return
	}
	if err := auth.CheckPassword(pinHash, req.PIN); err != nil {
		_ = s.audit.LogRequest(r.Context(), r, nil, "route_pin_failed", "service", &service.ID, map[string]any{"service_id": service.ID})
		writeError(w, stdhttp.StatusUnauthorized, "invalid_pin", "invalid route pin")
		return
	}
	bridgeURL, err := s.buildRouteAccessBridgeURL(r, service, auth.RouteGrant{Method: domain.AccessMethodPIN, PINFingerprint: s.auth.PINFingerprint(pinHash)})
	if errors.Is(err, errWildcardReturnTarget) {
		writeError(w, stdhttp.StatusBadRequest, "invalid_return_target", err.Error())
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, nil, "route_pin_succeeded", "service", &service.ID, map[string]any{"service_id": service.ID})
	writeJSON(w, stdhttp.StatusOK, map[string]any{"ok": true, "bridge_url": bridgeURL})
}

func (s *Server) handleRouteRequestEmailCode(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req routeEmailCodeRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}

	service, err := s.services.GetByID(r.Context(), req.ServiceID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	terms, _ := s.termsNow(*service)
	if terms.Method != domain.AccessMethodEmailCode {
		writeError(w, stdhttp.StatusBadRequest, "invalid_access_method", "service is not protected by an email code")
		return
	}
	if !s.enforceNodeRateLimit(w, r, fmt.Sprintf("route_email_request:%d", service.ID), s.cfg.AuthRateLimit.LoginAttempts, s.cfg.AuthRateLimit.Window) {
		return
	}
	refused := validateRouteEmailDomain(req.Email, terms.Config)
	result, deliver, err := s.auth.RequestRouteEmailCode(r.Context(), service.ID, req.Email, refused == nil, s.requestMeta(r), s.cfg.AllowInsecureDevMode && s.cfg.OTP.ResponseIncludesCode)
	if err != nil {
		_ = s.audit.LogRequest(r.Context(), r, nil, "route_email_code_request_failed", "service", &service.ID, map[string]any{"service_id": service.ID, "email": req.Email})
		if errors.Is(err, auth.ErrRateLimited) {
			writeError(w, stdhttp.StatusTooManyRequests, "rate_limited", "too many code requests")
			return
		}
		if errors.Is(err, auth.ErrOTPDisabled) {
			writeError(w, stdhttp.StatusNotFound, "otp_disabled", "email code login is disabled")
			return
		}
		if errors.Is(err, auth.ErrSMTPNotConfigured) {
			writeError(w, stdhttp.StatusConflict, "smtp_not_configured", "smtp is not configured for email delivery")
			return
		}
		s.internalError(w, err)
		return
	}

	if refused != nil {
		_ = s.audit.LogRequest(r.Context(), r, nil, "route_email_code_request_failed", "service", &service.ID, map[string]any{"service_id": service.ID, "email": req.Email, "reason": refused.Error()})
		writeJSON(w, stdhttp.StatusOK, result)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, nil, "route_email_code_requested", "service", &service.ID, map[string]any{"service_id": service.ID, "email": req.Email, "expires_at": result.ExpiresAt})
	s.deliverCode(r, deliver, "route_email_code_request_failed", "service", &service.ID, map[string]any{"service_id": service.ID, "email": req.Email})
	writeJSON(w, stdhttp.StatusOK, result)
}

func (s *Server) handleRouteVerifyEmailCode(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req routeVerifyEmailCodeRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}

	service, err := s.services.GetByID(r.Context(), req.ServiceID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	terms, _ := s.termsNow(*service)
	if terms.Method != domain.AccessMethodEmailCode {
		writeError(w, stdhttp.StatusBadRequest, "invalid_access_method", "service is not protected by an email code")
		return
	}
	if err := validateRouteEmailDomain(req.Email, terms.Config); err != nil {
		_ = s.audit.LogRequest(r.Context(), r, nil, "route_email_code_verify_failed", "service", &service.ID, map[string]any{"service_id": service.ID, "email": req.Email, "reason": err.Error()})
		writeError(w, stdhttp.StatusUnauthorized, "invalid_code", "invalid email or code")
		return
	}
	if !s.enforceNodeRateLimit(w, r, fmt.Sprintf("route_email_verify:%d", service.ID), s.cfg.AuthRateLimit.LoginAttempts, s.cfg.AuthRateLimit.Window) {
		return
	}
	if err := s.auth.VerifyRouteEmailCode(r.Context(), service.ID, req.Email, req.Code); err != nil {
		_ = s.audit.LogRequest(r.Context(), r, nil, "route_email_code_verify_failed", "service", &service.ID, map[string]any{"service_id": service.ID, "email": req.Email})
		switch {
		case errors.Is(err, auth.ErrOTPExpired):
			writeError(w, stdhttp.StatusUnauthorized, "code_expired", "email code expired")
		case errors.Is(err, auth.ErrOTPUsed):
			writeError(w, stdhttp.StatusUnauthorized, "code_used", "email code was already used")
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeError(w, stdhttp.StatusUnauthorized, "invalid_code", "invalid email or code")
		default:
			s.internalError(w, err)
		}
		return
	}
	bridgeURL, err := s.buildRouteAccessBridgeURL(r, service, auth.RouteGrant{Method: domain.AccessMethodEmailCode, Email: req.Email})
	if errors.Is(err, errWildcardReturnTarget) {
		writeError(w, stdhttp.StatusBadRequest, "invalid_return_target", err.Error())
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, nil, "route_email_code_verified", "service", &service.ID, map[string]any{"service_id": service.ID, "email": req.Email})
	writeJSON(w, stdhttp.StatusOK, map[string]any{"ok": true, "bridge_url": bridgeURL})
}

var errWildcardReturnTarget = errors.New("login is not enabled for this subdomain")

func (s *Server) buildRouteAccessBridgeURL(r *stdhttp.Request, service *domain.Service, grant auth.RouteGrant) (string, error) {
	host := domain.ServiceHost(*service)
	if strings.TrimSpace(host) == "" {
		return "", fmt.Errorf("service has no host")
	}
	returnTo := strings.TrimSpace(r.URL.Query().Get("returnTo"))
	if returnTo == "" {
		returnTo = strings.TrimSpace(r.Header.Get("X-Portlyn-Return-To"))
	}
	if domain.IsWildcardHost(host) {
		parsed, err := url.Parse(returnTo)
		if err != nil || !domain.HostMatches(host, parsed.Hostname()) || !domain.LoginAllowedOnHost(*service, parsed.Hostname()) {
			return "", errWildcardReturnTarget
		}
		host = strings.ToLower(parsed.Hostname())
	}
	grant.ServiceID = service.ID
	token, err := s.auth.IssueRouteAccessBridgeToken(grant, host, returnTo)
	if err != nil {
		return "", err
	}
	// Only a hub that is used without HTTPS altogether hands over without it.
	scheme := "https"
	if s.cfg.AllowInsecureDevMode || (!s.requestSecure(r) && strings.HasPrefix(s.cfg.FrontendBaseURL, "http://")) {
		scheme = "http"
	}
	values := url.Values{}
	values.Set("token", token)
	if returnTo != "" {
		values.Set("returnTo", returnTo)
	}
	return scheme + "://" + host + s.sharedPort(returnTo) + "/_portlyn/route-access?" + values.Encode(), nil
}

// sharedPort keeps the port of the address when the dashboard is on it as well.
// Behind a port mapping the hub serves everything on one unusual port.
func (s *Server) sharedPort(address string) string {
	visited, err := url.Parse(address)
	if err != nil || visited.Port() == "" {
		return ""
	}
	dashboard, err := url.Parse(s.dashboardURL())
	if err != nil || dashboard.Port() != visited.Port() {
		return ""
	}
	return ":" + visited.Port()
}

func (s *Server) buildRouteAuthServiceResponse(service domain.Service) routeAuthServiceResponse {
	terms, inheritedFrom := s.termsNow(service)
	response := routeAuthServiceResponse{
		ID:                    service.ID,
		Name:                  service.Name,
		DomainName:            domain.ServiceHost(service),
		Path:                  service.Path,
		AccessMode:            terms.Policy.AccessMode,
		AccessMethod:          terms.Method,
		AccessMethodConfig:    publicAccessMethodConfig(terms.Method, terms.Config),
		AccessMessage:         strings.TrimSpace(service.AccessMessage),
		ServiceOverridesGroup: strings.TrimSpace(service.AccessMethod) != "",
	}
	if inheritedFrom != nil {
		response.InheritedFromGroup = &routeAuthGroupBrief{ID: inheritedFrom.ID, Name: inheritedFrom.Name}
	}
	return response
}

func validateRouteEmailDomain(email string, config domain.JSONObject) error {
	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	allowedEmails := normalizeAllowedEmails(stringSliceFromAny(config["allowed_emails"]))
	if len(allowedEmails) > 0 {
		for _, allowedEmail := range allowedEmails {
			if normalizedEmail == allowedEmail {
				return nil
			}
		}
		return fmt.Errorf("email address not allowed")
	}
	allowed := strings.ToLower(strings.TrimSpace(stringValueFromAny(config["allowed_email_domain"])))
	if allowed == "" {
		return nil
	}
	parts := strings.Split(normalizedEmail, "@")
	if len(parts) != 2 || parts[1] != strings.TrimPrefix(allowed, "@") {
		return fmt.Errorf("email domain not allowed")
	}
	return nil
}

func normalizeBridgeHost(value string) string {
	trimmed := strings.ToLower(strings.TrimSpace(value))
	if trimmed == "" {
		return ""
	}
	if parsed, err := url.Parse(trimmed); err == nil && parsed.Host != "" {
		return parsed.Hostname()
	}
	if strings.Contains(trimmed, ":") {
		if parsed, err := url.Parse("http://" + trimmed); err == nil {
			return parsed.Hostname()
		}
	}
	return trimmed
}

func parseBearerToken(header string) string {
	header = strings.TrimSpace(header)
	if !strings.HasPrefix(header, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
}
