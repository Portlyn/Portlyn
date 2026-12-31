package http

import (
	stdhttp "net/http"
	"slices"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/lockdown"
	"portlyn/internal/networks"
	"portlyn/internal/proxy"
)

type lockdownRequest struct {
	Active *bool `json:"active" validate:"required"`
}

type lockdownResponse struct {
	domain.Lockdown
	// Services and Ports are what a lockdown closes, StaysOpen what it leaves.
	Services  []string `json:"services"`
	Ports     []string `json:"ports"`
	StaysOpen []string `json:"stays_open"`
}

// SetAccessControl hands over what the proxy and the ports use as well.
func (s *Server) SetAccessControl(book *networks.Book, lock *lockdown.Switch) {
	s.networks = book
	s.lockdown = lock
}

func (s *Server) handleGetLockdown(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.writeLockdown(w, r, s.lockdown.State())
}

func (s *Server) handleSetLockdown(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req lockdownRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	by := ""
	if user, ok := auth.UserFromContext(r.Context()); ok {
		by = user.Email
	}
	state, changed, err := s.lockdown.Set(r.Context(), *req.Active, by)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if changed {
		_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), lockdown.AuditAction(state.Active), "lockdown", nil, nil)
	}
	s.writeLockdown(w, r, state)
}

func (s *Server) writeLockdown(w stdhttp.ResponseWriter, r *stdhttp.Request, state domain.Lockdown) {
	services, err := s.services.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	ports, err := s.portForwards.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := lockdownResponse{Lockdown: state, Services: []string{}, Ports: []string{}, StaysOpen: []string{}}
	for _, item := range services {
		switch {
		case !item.Enabled || !opensWithoutAccount(item):
		case item.StaysOpen:
			out.StaysOpen = append(out.StaysOpen, item.Name)
		default:
			out.Services = append(out.Services, item.Name)
		}
	}
	for _, item := range ports {
		switch {
		case !item.Enabled:
		case item.StaysOpen:
			out.StaysOpen = append(out.StaysOpen, item.Name)
		default:
			out.Ports = append(out.Ports, item.Name)
		}
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func opensWithoutAccount(item domain.Service) bool {
	policy, method, config, _ := proxy.EffectiveAccessForService(item)
	demand := domain.ClientCertDemand(method, config)
	if method == domain.AccessMethodPIN || method == domain.AccessMethodEmailCode || demand == domain.ClientCertOnly || demand == domain.ClientCertAccepted {
		return true
	}
	return policy.AccessMode == domain.AccessModePublic && method != domain.AccessMethodOIDCOnly || hasRule(item, domain.AccessRuleAllow)
}

func hasRule(item domain.Service, action string) bool {
	return slices.ContainsFunc(proxy.EffectiveRulesForService(item), func(rule domain.AccessRule) bool { return rule.Action == action })
}

// effectiveAccess is what the proxy asks of visitors at this moment.
func (s *Server) effectiveAccess(item domain.Service) (domain.AccessPolicy, string, domain.JSONObject, *domain.ServiceGroup) {
	policy, method, config, group := proxy.EffectiveAccessForService(item)
	if s.lockdown.Closes(item.StaysOpen) {
		policy, method, config = proxy.AccessDuringLockdown(policy, method, config)
	}
	return policy, method, config, group
}
