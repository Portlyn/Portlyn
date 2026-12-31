package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"slices"
	"strconv"
	"strings"

	"portlyn/internal/acme"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func (s *Server) certificateResponse(item *domain.Certificate) *domain.Certificate {
	item.DNSProvider = sanitizeDNSProvider(s.dataSecrets(), item.DNSProvider)
	return item
}

func (s *Server) handleListCertificates(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.certificates.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	for i := range items {
		s.certificateResponse(&items[i])
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

func (s *Server) handleGetCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadCertificate(w, r)
	if !ok {
		return
	}
	writeJSON(w, stdhttp.StatusOK, s.certificateResponse(item))
}

func (s *Server) handleCreateCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createCertificateRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if len(req.DNSProviderConfig) > 0 {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "inline dns_provider_config is not supported; create a DNS provider resource and reference it")
		return
	}
	names := req.Names
	if len(names) == 0 {
		names = append([]string{req.PrimaryDomain}, req.SANs...)
	}
	item := &domain.Certificate{
		DomainID:          req.DomainID,
		PrimaryDomain:     names[0],
		Type:              req.Type,
		Status:            domain.CertificateStatusPending,
		ChallengeType:     req.ChallengeType,
		Issuer:            req.Issuer,
		IsAutoRenew:       req.IsAutoRenew == nil || *req.IsAutoRenew,
		RenewalWindowDays: req.RenewalWindowDays,
		DNSProviderID:     req.DNSProviderID,
	}
	if req.ExpiresAt != nil {
		item.ExpiresAt = req.ExpiresAt.UTC()
	}
	for _, name := range names[1:] {
		item.SANs = append(item.SANs, domain.CertificateSAN{DomainName: name})
	}
	if !s.completeCertificate(w, r, item) {
		return
	}
	if err := s.certificates.Create(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "create", "certificate", &item.ID, item)
	s.startCertificate(r.Context(), item.ID)
	if parseBoolQuery(r, "sync") && s.acme != nil {
		waitCtx, cancel := context.WithTimeout(r.Context(), providerTimeout)
		defer cancel()
		s.acme.Wait(waitCtx, item.ID)
	}
	s.answerCertificate(w, r, stdhttp.StatusCreated, item.ID)
}

func (s *Server) handleUpdateCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadCertificate(w, r)
	if !ok {
		return
	}
	var req updateCertificateRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if len(req.DNSProviderConfig) > 0 {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "inline dns_provider_config is not supported; create or update a DNS provider resource instead")
		return
	}
	if item.Imported {
		writeError(w, stdhttp.StatusConflict, "certificate_imported", "An imported certificate only changes with a new file")
		return
	}
	before := *item
	before.SANs = slices.Clone(item.SANs)
	if req.DomainID != nil {
		item.DomainID = *req.DomainID
	}
	if req.Type != nil {
		item.Type = *req.Type
	}
	if req.PrimaryDomain != nil {
		item.PrimaryDomain = *req.PrimaryDomain
	}
	if req.ChallengeType != nil {
		item.ChallengeType = *req.ChallengeType
	}
	if req.Issuer != nil {
		item.Issuer = *req.Issuer
	}
	if req.ExpiresAt != nil {
		item.ExpiresAt = *req.ExpiresAt
	}
	if req.IsAutoRenew != nil {
		item.IsAutoRenew = *req.IsAutoRenew
	}
	if req.RenewalWindowDays != nil {
		item.RenewalWindowDays = *req.RenewalWindowDays
	}
	if req.DNSProviderID != nil {
		item.DNSProviderID = req.DNSProviderID
	}
	if req.SANs != nil {
		item.SANs = item.SANs[:0]
		for _, name := range *req.SANs {
			item.SANs = append(item.SANs, domain.CertificateSAN{DomainName: name})
		}
	}
	if !s.completeCertificate(w, r, item) {
		return
	}

	again := item.Status == domain.CertificateStatusFailed || !sameCertificate(&before, item)
	if again {
		item.Status = domain.CertificateStatusPending
		item.FailureCount, item.NextAttemptAt = 0, nil
	}
	if err := s.certificates.Update(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "certificate", &item.ID, item)
	if again {
		s.startCertificate(r.Context(), item.ID)
	}
	s.answerCertificate(w, r, stdhttp.StatusOK, item.ID)
}

func sameCertificate(a, b *domain.Certificate) bool {
	provider := func(item *domain.Certificate) uint {
		if item.DNSProviderID == nil {
			return 0
		}
		return *item.DNSProviderID
	}
	return slices.Equal(certificateDomainNames(a), certificateDomainNames(b)) &&
		a.ChallengeType == b.ChallengeType && a.Issuer == b.Issuer && provider(a) == provider(b)
}

func (s *Server) handleDeleteCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadCertificate(w, r)
	if !ok {
		return
	}
	if err := s.certificates.Delete(r.Context(), item.ID); err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.removeCertificateFiles(r, item)
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) removeCertificateFiles(r *stdhttp.Request, item *domain.Certificate) {
	if s.acme != nil {
		if err := s.acme.Remove(r.Context(), item); err != nil {
			s.logger.Warn("certificate delete: removing the stored files failed", "id", item.ID, "error", err)
		}
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "certificate", &item.ID, map[string]any{"id": item.ID})
}

// forgetCertificates is for those that were deleted together with their domain.
// A name below it that has a domain of its own can have used one of them.
func (s *Server) forgetCertificates(r *stdhttp.Request, items []domain.Certificate) {
	for i := range items {
		s.removeCertificateFiles(r, &items[i])
	}
	if s.acme == nil || len(items) == 0 {
		return
	}
	if err := s.acme.EnsureAll(r.Context()); err != nil {
		s.logger.Warn("requesting missing certificates failed", "error", err)
	}
}

// Requesting a certificate can take minutes, so these three only start the work.
func (s *Server) handleRetryCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.restartCertificate(w, r, "retry", domain.CertificateStatusPending)
}

func (s *Server) handleRenewCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.restartCertificate(w, r, "renew", domain.CertificateStatusRenewing)
}

func (s *Server) handleSyncCertificateStatus(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.restartCertificate(w, r, "sync_status", domain.CertificateStatusPending)
}

func (s *Server) restartCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request, action, status string) {
	item, ok := s.loadCertificate(w, r)
	if !ok {
		return
	}
	if item.Imported {
		writeError(w, stdhttp.StatusConflict, "certificate_imported", "An imported certificate only changes with a new file")
		return
	}
	if err := s.certificates.SetStatus(r.Context(), item.ID, status); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "certificate", &item.ID, map[string]any{"certificate_id": item.ID})
	s.startCertificate(r.Context(), item.ID)
	s.answerCertificate(w, r, stdhttp.StatusAccepted, item.ID)
}

func (s *Server) startCertificate(ctx context.Context, id uint) {
	if s.acme != nil && ctx.Err() == nil {
		s.acme.Request(id)
	}
}

func (s *Server) answerCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request, status int, id uint) {
	item, err := s.certificates.GetByID(context.WithoutCancel(r.Context()), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	writeJSON(w, status, s.certificateResponse(item))
}

func (s *Server) handleImportCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req importOwnCertificateRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	s.importCertificate(w, r, nil, req.CertificatePEM, req.PrivateKeyPEM)
}

func (s *Server) handleImportCertificatePEM(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadCertificate(w, r)
	if !ok {
		return
	}
	var req importCertificatePEMRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	s.importCertificate(w, r, item, req.CertificatePEM, req.PrivateKeyPEM)
}

// importCertificate puts a file into place of the given certificate, of one with
// the same name, or adds a new one.
func (s *Server) importCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request, item *domain.Certificate, certPEM, keyPEM string) {
	own, err := acme.ReadOwnCertificate(certPEM, keyPEM)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "invalid_certificate", capitalized(err.Error()))
		return
	}
	domains, err := s.domains.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	var base *domain.Domain
	for _, name := range own.Names {
		if base = domain.DomainOf(name, domains); base != nil {
			break
		}
	}
	if base == nil {
		writeError(w, stdhttp.StatusBadRequest, "domain_missing", fmt.Sprintf("The certificate is for %s. Add the domain first", strings.Join(own.Names, ", ")))
		return
	}
	status := stdhttp.StatusOK
	if item == nil {
		known, err := s.certificates.List(r.Context())
		if err != nil {
			s.internalError(w, err)
			return
		}
		if index := slices.IndexFunc(known, func(other domain.Certificate) bool { return other.PrimaryDomain == own.Names[0] }); index >= 0 {
			item = &known[index]
		} else {
			item, status = &domain.Certificate{RenewalWindowDays: 30}, stdhttp.StatusCreated
		}
	}
	item.DomainID, item.Domain = base.ID, domain.Domain{}
	if err := s.acme.Import(r.Context(), item, own); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "import_pem", "certificate", &item.ID, map[string]any{"certificate_id": item.ID, "names": own.Names})
	s.answerCertificate(w, r, status, item.ID)
}

// completeCertificate fills in what the request left open and checks the rest.
func (s *Server) completeCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request, item *domain.Certificate) bool {
	err := s.validateAndHydrateCertificate(r.Context(), item)
	switch {
	case err == nil:
		return true
	case errors.Is(err, store.ErrNotFound):
		s.handleStoreError(w, err)
	default:
		writeError(w, stdhttp.StatusBadRequest, "validation_error", capitalized(err.Error()))
	}
	return false
}

func certificateDomainNames(item *domain.Certificate) []string {
	names := make([]string, 0, len(item.SANs)+1)
	if primary := strings.TrimSpace(item.PrimaryDomain); primary != "" {
		names = append(names, primary)
	} else if strings.TrimSpace(item.Domain.Name) != "" {
		names = append(names, strings.TrimSpace(item.Domain.Name))
	}
	for _, san := range item.SANs {
		if name := strings.TrimSpace(san.DomainName); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// requestDomainCertificates starts everything a domain and its services lack.
func (s *Server) requestDomainCertificates(w stdhttp.ResponseWriter, r *stdhttp.Request, item domain.Domain, trigger string) {
	if s.acme == nil {
		return
	}
	created, err := s.acme.EnsureDomain(r.Context(), item)
	if err != nil {
		s.logger.Warn("requesting the certificates of a domain failed", "domain", item.Name, "error", err)
	}
	for _, certificate := range created {
		s.logRequestedCertificate(r, certificate, trigger)
	}
	if len(created) > 0 {
		w.Header().Set("X-Portlyn-Auto-Certificate-Id", strconv.FormatUint(uint64(created[0].ID), 10))
	}
}

func (s *Server) requestServiceCertificate(r *stdhttp.Request, item domain.Service) {
	for _, certificate := range s.ensureServiceCertificate(r.Context(), item) {
		s.logRequestedCertificate(r, certificate, "service")
	}
}

func (s *Server) ensureServiceCertificate(ctx context.Context, item domain.Service) []domain.Certificate {
	if s.acme == nil {
		return nil
	}
	created, err := s.acme.EnsureService(ctx, item)
	if err != nil {
		s.logger.Warn("requesting the certificate of a service failed", "service_id", item.ID, "error", err)
	}
	return created
}

func (s *Server) requestDashboardCertificate(r *stdhttp.Request) {
	if s.acme == nil {
		return
	}
	s.acme.ReloadSettings()
	created, err := s.acme.EnsureDashboard(r.Context())
	if err != nil {
		s.logger.Warn("requesting the certificate of the dashboard failed", "error", err)
	}
	for _, certificate := range created {
		s.logRequestedCertificate(r, certificate, "dashboard")
	}
}

func (s *Server) logRequestedCertificate(r *stdhttp.Request, item domain.Certificate, trigger string) {
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "auto_create", "certificate", &item.ID, map[string]any{
		"certificate_id": item.ID,
		"domain":         item.PrimaryDomain,
		"trigger":        trigger,
	})
}

func capitalized(text string) string {
	if text == "" {
		return text
	}
	return strings.ToUpper(text[:1]) + text[1:]
}
