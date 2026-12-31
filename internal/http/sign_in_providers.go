package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"regexp"
	"slices"
	"strings"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

var emailDomainPattern = regexp.MustCompile(`^([a-z0-9-]+\.)+[a-z0-9-]{2,}$`)

type signInProviderRequest struct {
	Name                 string                `json:"name" validate:"required,max=64"`
	Kind                 string                `json:"kind" validate:"required,oneof=google microsoft github authentik authelia keycloak pocketid zitadel kanidm other"`
	Enabled              bool                  `json:"enabled"`
	IssuerURL            string                `json:"issuer_url" validate:"max=512"`
	ClientID             string                `json:"client_id" validate:"required,max=255"`
	ClientSecret         string                `json:"client_secret" validate:"max=4096"`
	AllowPrivateAddress  bool                  `json:"allow_private_address"`
	Newcomers            string                `json:"newcomers" validate:"required,oneof=nobody domains everybody"`
	EmailDomains         []string              `json:"email_domains" validate:"max=100"`
	ApproveNewcomers     bool                  `json:"approve_newcomers"`
	LinkByEmail          bool                  `json:"link_by_email"`
	RequireVerifiedEmail bool                  `json:"require_verified_email"`
	GroupsClaim          string                `json:"groups_claim" validate:"max=255"`
	AdminValues          []string              `json:"admin_values" validate:"max=100,dive,max=255"`
	GroupMappings        []groupMappingRequest `json:"group_mappings" validate:"max=200,dive"`
}

type groupMappingRequest struct {
	GroupID uint     `json:"group_id" validate:"required"`
	Values  []string `json:"values" validate:"required,min=1,max=100,dive,required,max=255"`
}

type signInProviderResponse struct {
	*domain.SignInProvider
	RedirectURL            string `json:"redirect_url"`
	ClientSecretConfigured bool   `json:"client_secret_configured"`
}

func (s *Server) providerResponse(r *stdhttp.Request, p *domain.SignInProvider) signInProviderResponse {
	return signInProviderResponse{SignInProvider: p, RedirectURL: s.auth.RedirectURL(r.Context(), p), ClientSecretConfigured: p.ClientSecret != ""}
}

func (s *Server) handleListSignInProviders(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.auth.SignInProviders().List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]signInProviderResponse, 0, len(items))
	for i := range items {
		out = append(out, s.providerResponse(r, &items[i]))
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"items": out, "redirect_url": s.auth.RedirectURL(r.Context(), &domain.SignInProvider{})})
}

func (s *Server) handleCreateSignInProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.saveSignInProvider(w, r, &domain.SignInProvider{}, "create", stdhttp.StatusCreated)
}

func (s *Server) handleUpdateSignInProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if item, ok := s.loadSignInProvider(w, r); ok {
		s.saveSignInProvider(w, r, item, "update", stdhttp.StatusOK)
	}
}

func (s *Server) loadSignInProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.SignInProvider, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.auth.SignInProviderByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func (s *Server) saveSignInProvider(w stdhttp.ResponseWriter, r *stdhttp.Request, item *domain.SignInProvider, action string, status int) {
	var req signInProviderRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	before := *item
	if message := req.applyTo(item); message != "" {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", message)
		return
	}
	// The secret would go to whoever is at the new address.
	if item.ID != 0 && req.ClientSecret == "" && (item.Kind != before.Kind || !sameAddress(item.IssuerURL, before.IssuerURL)) {
		writeError(w, stdhttp.StatusBadRequest, "client_secret_required", "enter the client secret again when the address changes")
		return
	}
	if item.ClientSecret == "" {
		writeError(w, stdhttp.StatusBadRequest, "client_secret_required", "a client secret is required")
		return
	}
	if taken, err := s.auth.SignInProviders().NameTaken(r.Context(), item.Name, item.ID); err != nil {
		s.internalError(w, err)
		return
	} else if taken {
		writeError(w, stdhttp.StatusConflict, "name_in_use", "another provider has this name")
		return
	}
	if !item.Enabled && before.Enabled && !s.maySwitchOff(w, r, item.ID) {
		return
	}
	if !s.discoverProvider(w, r, item, &before) || !s.maySwapProvider(w, r, item, &before) {
		return
	}
	if err := s.auth.SignInProviders().Save(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "sign_in_provider", &item.ID, map[string]any{
		"name": item.Name, "kind": item.Kind, "enabled": item.Enabled, "issuer_url": item.IssuerURL, "newcomers": item.Newcomers,
		"admin_values": item.AdminValues, "client_secret_changed": req.ClientSecret != "",
	})
	writeJSON(w, status, s.providerResponse(r, item))
}

// maySwapProvider keeps the connections of one provider from counting for another
// one. GitHub numbers its accounts on every server from one.
func (s *Server) maySwapProvider(w stdhttp.ResponseWriter, r *stdhttp.Request, item, before *domain.SignInProvider) bool {
	if item.ID == 0 || sameAddress(item.IssuerURL, before.IssuerURL) || (item.Kind == before.Kind && item.Kind != domain.ProviderKindGitHub) {
		return true
	}
	connected, err := s.auth.SignInProviders().HasIdentities(r.Context(), item.ID)
	if err != nil {
		s.internalError(w, err)
		return false
	}
	if connected {
		writeError(w, stdhttp.StatusConflict, "provider_in_use", "people already sign in with this provider, create a new one instead")
	}
	return !connected
}

// discoverProvider only asks the provider when that can change something. A
// provider that is down can still be switched off or get other rules.
func (s *Server) discoverProvider(w stdhttp.ResponseWriter, r *stdhttp.Request, item, before *domain.SignInProvider) bool {
	unchanged := item.ID != 0 && item.Kind == before.Kind && sameAddress(item.IssuerURL, before.IssuerURL) && item.AllowPrivateAddress == before.AllowPrivateAddress
	if unchanged && (!item.Enabled || before.Enabled) {
		item.IssuerURL = before.IssuerURL
		return true
	}
	discover := s.auth.Discover
	if s.setup.rehearsal {
		discover = func(_ context.Context, item *domain.SignInProvider) error { return s.auth.CheckProviderAddress(item) }
	}
	err := discover(r.Context(), item)
	if err == nil {
		return true
	}
	s.writeProviderError(w, err)
	return false
}

func sameAddress(a, b string) bool {
	return strings.TrimRight(strings.TrimSpace(a), "/") == strings.TrimRight(strings.TrimSpace(b), "/")
}

func (s *Server) writeProviderError(w stdhttp.ResponseWriter, err error) {
	var problem *auth.ProviderError
	if errors.As(err, &problem) {
		writeError(w, stdhttp.StatusBadGateway, problem.Code, problem.Message)
		return
	}
	s.internalError(w, err)
}

// maySwitchOff keeps the last provider while passwords are switched off.
func (s *Server) maySwitchOff(w stdhttp.ResponseWriter, r *stdhttp.Request, id uint) bool {
	settings, err := s.appSettings.Get(r.Context())
	if errors.Is(err, store.ErrNotFound) {
		return true
	}
	if err != nil {
		s.internalError(w, err)
		return false
	}
	others := slices.ContainsFunc(s.auth.OfferedProviders(r.Context(), nil), func(p auth.OfferedProvider) bool { return p.ID != id })
	if settings.LocalLoginDisabled && !others {
		writeError(w, stdhttp.StatusConflict, "last_sign_in", "sign-in with password is turned off, so nobody could sign in without this provider")
		return false
	}
	return true
}

func (req *signInProviderRequest) applyTo(item *domain.SignInProvider) string {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return "a name is required"
	}
	domains := domain.JSONStringSlice{}
	for _, raw := range req.EmailDomains {
		value := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(raw)), "@")
		if !emailDomainPattern.MatchString(value) {
			return raw + " is not a domain"
		}
		domains = append(domains, value)
	}
	if req.Newcomers == domain.NewcomersDomains && len(domains) == 0 {
		return "at least one domain is required"
	}
	mappings := domain.GroupMappingList{}
	for _, mapping := range req.GroupMappings {
		mappings = append(mappings, domain.GroupMapping{GroupID: mapping.GroupID, Values: mapping.Values})
	}
	admins := domain.JSONStringSlice{}
	for _, value := range req.AdminValues {
		if value = strings.TrimSpace(value); value != "" {
			admins = append(admins, value)
		}
	}
	claim := strings.TrimSpace(req.GroupsClaim)
	if claim == "" && (len(admins) > 0 || len(mappings) > 0) {
		return "the claim with the groups is required"
	}

	item.Name, item.Kind, item.Enabled = req.Name, req.Kind, req.Enabled
	item.IssuerURL, item.ClientID = strings.TrimSpace(req.IssuerURL), strings.TrimSpace(req.ClientID)
	if item.IssuerURL == "" {
		item.IssuerURL = auth.DefaultProviderAddress(item.Kind)
	}
	if req.ClientSecret != "" {
		item.ClientSecret = req.ClientSecret
	}
	item.AllowPrivateAddress = req.AllowPrivateAddress
	item.Newcomers, item.EmailDomains, item.ApproveNewcomers = req.Newcomers, domains, req.ApproveNewcomers
	item.LinkByEmail, item.RequireVerifiedEmail = req.LinkByEmail, req.RequireVerifiedEmail
	item.GroupsClaim, item.AdminValues, item.GroupMappings = claim, admins, mappings
	return ""
}

func (s *Server) handleDeleteSignInProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadSignInProvider(w, r)
	if !ok || (item.Enabled && !s.maySwitchOff(w, r, item.ID)) {
		return
	}
	if err := s.auth.SignInProviders().Delete(r.Context(), item.ID); err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.auth.InvalidateAll()
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "sign_in_provider", &item.ID, map[string]any{"name": item.Name})
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleTestSignInProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadSignInProvider(w, r)
	if !ok {
		return
	}
	url, err := s.auth.StartTest(w, r, item, *s.currentUserID(r), s.requestSecure(r))
	if err != nil {
		s.writeProviderError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"url": url})
}
