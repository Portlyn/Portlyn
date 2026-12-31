package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"net/netip"
	"strings"
	"time"

	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
	"portlyn/internal/secureconfig"
	"portlyn/internal/store"
)

const providerTaken = "A DNS provider with this name already exists"

func sanitizeDNSProvider(secrets [][]byte, item *domain.DNSProvider) *domain.DNSProvider {
	if item == nil {
		return nil
	}
	out := *item
	config, err := secureconfig.DecryptJSONAuto(secrets, item.ConfigEncrypted)
	if err == nil {
		out.MaskedConfig = domain.JSONObject(secureconfig.MaskConfig(config))
	}
	out.ConfigEncrypted = ""
	return &out
}

func sanitizeDNSProviders(secrets [][]byte, items []domain.DNSProvider) []domain.DNSProvider {
	out := make([]domain.DNSProvider, 0, len(items))
	for i := range items {
		item := sanitizeDNSProvider(secrets, &items[i])
		if item != nil {
			out = append(out, *item)
		}
	}
	return out
}

func (s *Server) handleListDNSProviders(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.dnsProviders.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, sanitizeDNSProviders(s.dataSecrets(), items))
}

func (s *Server) handleGetDNSProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadDNSProvider(w, r)
	if !ok {
		return
	}
	writeJSON(w, stdhttp.StatusOK, sanitizeDNSProvider(s.dataSecrets(), item))
}

func (s *Server) handleListDNSProviderTypes(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	writeJSON(w, stdhttp.StatusOK, dnsprovider.Types())
}

func (s *Server) handleCreateDNSProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createDNSProviderRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item := &domain.DNSProvider{
		Name:                strings.TrimSpace(req.Name),
		Type:                req.Type,
		IsActive:            req.Active == nil || *req.Active,
		SupportedChallenges: domain.JSONStringSlice{domain.CertificateChallengeDNS01},
	}
	if !s.setProviderConfig(w, item, req.Config) {
		return
	}
	if err := s.dnsProviders.Create(r.Context(), item); err != nil {
		s.handleWriteError(w, err, providerTaken)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "create", "dns_provider", &item.ID, map[string]any{"name": item.Name, "type": item.Type})
	if err := s.checkDNSProvider(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusCreated, sanitizeDNSProvider(s.dataSecrets(), item))
}

func (s *Server) setProviderConfig(w stdhttp.ResponseWriter, item *domain.DNSProvider, config map[string]string) bool {
	config, err := dnsprovider.Validate(item.Type, config)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", capitalized(err.Error()))
		return false
	}
	encrypted, err := s.dataEncryptJSON(config)
	if err != nil {
		s.internalError(w, err)
		return false
	}
	item.ConfigEncrypted = encrypted
	item.HasStoredSecret = len(config) > 0
	return true
}

func (s *Server) handleUpdateDNSProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadDNSProvider(w, r)
	if !ok {
		return
	}
	var req updateDNSProviderRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	resumed := req.Active != nil && *req.Active && !item.IsActive
	if req.Name != nil {
		item.Name = strings.TrimSpace(*req.Name)
	}
	if req.Active != nil {
		item.IsActive = *req.Active
	}
	moved := req.Type != nil && *req.Type != item.Type
	if moved {
		item.Type = *req.Type
	}
	if (moved || req.Config != nil) && !s.setProviderConfig(w, item, req.Config) {
		return
	}
	if err := s.dnsProviders.Update(r.Context(), item); err != nil {
		s.handleWriteError(w, err, providerTaken)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "dns_provider", &item.ID, map[string]any{"name": item.Name, "type": item.Type})
	if item.IsActive && (moved || resumed || req.Config != nil) {
		if err := s.checkDNSProvider(r.Context(), item); err != nil {
			s.internalError(w, err)
			return
		}
	}
	writeJSON(w, stdhttp.StatusOK, sanitizeDNSProvider(s.dataSecrets(), item))
}

func (s *Server) handleDeleteDNSProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.dnsProviders.Delete(r.Context(), id); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "dns_provider", &id, map[string]any{"id": id})
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleTestDNSProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadDNSProvider(w, r)
	if !ok {
		return
	}
	if err := s.checkDNSProvider(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "test", "dns_provider", &item.ID, map[string]any{"dns_provider_id": item.ID, "status": item.LastTestStatus})
	writeJSON(w, stdhttp.StatusOK, map[string]any{
		"id":            item.ID,
		"status":        item.LastTestStatus,
		"error":         item.LastTestError,
		"zones":         item.Zones,
		"tested_at":     item.LastTestedAt,
		"provider":      item.Name,
		"provider_type": item.Type,
	})
}

// Answers have to be there before the proxy in front of the API gives up.
const providerTimeout = 12 * time.Second

type dnsClient interface {
	Check(ctx context.Context, known []string) dnsprovider.Result
	PointTo(ctx context.Context, zone string, names []string, addresses []netip.Addr, replace bool) error
}

func (s *Server) dnsClientFor(item *domain.DNSProvider) (dnsClient, error) {
	config, err := s.dataDecryptJSON(item.ConfigEncrypted)
	if err != nil {
		return nil, err
	}
	return s.openDNSProvider(item.Type, config)
}

func openDNSProvider(name string, config map[string]string) (dnsClient, error) {
	return dnsprovider.Open(name, config)
}

// checkDNSProvider signs in at the provider and remembers the result. When it
// works, the domains it manages get what they still lack.
func (s *Server) checkDNSProvider(ctx context.Context, item *domain.DNSProvider) error {
	if s.setup.rehearsal {
		return nil
	}
	domains, err := s.domains.List(ctx)
	if err != nil {
		return err
	}
	known := make([]string, 0, len(domains))
	for _, base := range domains {
		known = append(known, base.Name)
	}
	result := dnsprovider.Result{Status: domain.DNSTestFailed, Zones: []string{}}
	if client, err := s.dnsClientFor(item); err != nil {
		result.Error = capitalized(err.Error())
	} else {
		checkCtx, cancel := context.WithTimeout(ctx, providerTimeout)
		defer cancel()
		result = client.Check(checkCtx, known)
	}
	now := time.Now().UTC()
	item.LastTestedAt = &now
	item.LastTestStatus, item.LastTestError = result.Status, result.Error
	if result.Status != domain.DNSTestUnreachable {
		item.Zones = domain.JSONStringSlice(result.Zones)
	}
	if err := s.dnsProviders.SaveTest(context.WithoutCancel(ctx), item); err != nil {
		return err
	}
	if result.Status == domain.DNSTestOK && item.IsActive && s.acme != nil {
		s.useDNSProvider(ctx, item, domains)
	}
	return nil
}

func (s *Server) useDNSProvider(ctx context.Context, item *domain.DNSProvider, domains []domain.Domain) {
	for _, base := range domains {
		provider, err := s.acme.ProviderFor(ctx, base)
		if err != nil || provider == nil || provider.ID != item.ID {
			continue
		}
		if _, err := s.acme.EnsureDomain(ctx, base); err != nil {
			s.logger.Warn("requesting the certificates of a domain failed", "domain", base.Name, "error", err)
		}
	}
	s.acme.RetryFailed(ctx, func(certificate domain.Certificate) bool {
		return certificate.DNSProviderID != nil && *certificate.DNSProviderID == item.ID
	})
}

// CheckNewDNSProviders signs in where nobody did yet, for example with the
// credentials from an earlier version.
func (s *Server) CheckNewDNSProviders(ctx context.Context) {
	items, err := s.dnsProviders.List(ctx)
	if err != nil {
		s.logger.Warn("list dns providers", "error", err)
		return
	}
	for i := range items {
		if !items[i].IsActive || len(items[i].Zones) > 0 || items[i].LastTestStatus == domain.DNSTestUnverified {
			continue
		}
		if err := s.checkDNSProvider(ctx, &items[i]); err != nil && ctx.Err() == nil {
			s.logger.Warn("checking a dns provider failed", "provider", items[i].Name, "error", err)
		}
	}
}

func (s *Server) dnsProviderExists(w stdhttp.ResponseWriter, r *stdhttp.Request, id *uint) bool {
	if id == nil {
		return true
	}
	if _, err := s.dnsProviders.GetByID(r.Context(), *id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", "This DNS provider does not exist")
			return false
		}
		s.internalError(w, err)
		return false
	}
	return true
}
