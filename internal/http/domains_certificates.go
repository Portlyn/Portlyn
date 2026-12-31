package http

import (
	"fmt"
	stdhttp "net/http"

	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

const domainTaken = "A domain with this name already exists"

func (s *Server) handleListDomains(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.domains.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

func (s *Server) handleCreateDomain(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createDomainRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}

	item := &domain.Domain{
		Name:          normalizeHostname(req.Name),
		Type:          req.Type,
		Provider:      req.Provider,
		Notes:         req.Notes,
		IPAllowlist:   normalizeStringList(req.IPAllowlist),
		IPBlocklist:   normalizeStringList(req.IPBlocklist),
		WWWRedirect:   derefString(req.WWWRedirect),
		DNSProviderID: req.DNSProviderID,
	}
	if !s.dnsProviderExists(w, r, item.DNSProviderID) {
		return
	}
	if !s.resolveNetworks(w, r, item.IPAllowlist, item.IPBlocklist) {
		return
	}
	if err := proxy.ValidateService(domain.Service{IPAllowlist: item.IPAllowlist, IPBlocklist: item.IPBlocklist}); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if err := s.checkWWWRedirect(r.Context(), item); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if err := s.domains.Create(r.Context(), item); err != nil {
		s.handleWriteError(w, err, domainTaken)
		return
	}
	if err := s.useWWWRedirect(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "create", "domain", &item.ID, item)

	if req.AutoCertificate == nil || *req.AutoCertificate {
		s.requestDomainCertificates(w, r, *item, "domain_create")
	}
	writeJSON(w, stdhttp.StatusCreated, item)
}

func (s *Server) handleGetDomain(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadDomain(w, r)
	if !ok {
		return
	}
	writeJSON(w, stdhttp.StatusOK, item)
}

func (s *Server) handleUpdateDomain(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadDomain(w, r)
	if !ok {
		return
	}
	previousHost := normalizeHostname(item.Name)
	affectedServices, err := s.services.ListByDomainID(r.Context(), item.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}

	var req updateDomainRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if req.Name != nil {
		item.Name = normalizeHostname(*req.Name)
	}
	if req.Type != nil {
		item.Type = *req.Type
	}
	if req.Provider != nil {
		item.Provider = *req.Provider
	}
	if req.Notes != nil {
		item.Notes = *req.Notes
	}
	if req.IPAllowlist != nil {
		item.IPAllowlist = normalizeStringList(*req.IPAllowlist)
	}
	if req.IPBlocklist != nil {
		item.IPBlocklist = normalizeStringList(*req.IPBlocklist)
	}
	if req.DNSProviderID != nil {
		item.DNSProviderID = nil
		if *req.DNSProviderID != 0 {
			item.DNSProviderID = req.DNSProviderID
		}
		if !s.dnsProviderExists(w, r, item.DNSProviderID) {
			return
		}
	}
	if req.WWWRedirect != nil && *req.WWWRedirect != item.WWWRedirect {
		item.WWWRedirect = *req.WWWRedirect
		if err := s.checkWWWRedirect(r.Context(), item); err != nil {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
			return
		}
	}

	if !s.resolveNetworks(w, r, item.IPAllowlist, item.IPBlocklist) {
		return
	}
	if err := proxy.ValidateService(domain.Service{IPAllowlist: item.IPAllowlist, IPBlocklist: item.IPBlocklist}); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if err := s.domains.Update(r.Context(), item); err != nil {
		s.handleWriteError(w, err, domainTaken)
		return
	}
	if err := s.invalidateServiceHostsForDomain(r.Context(), previousHost, item.Name, affectedServices); err != nil {
		s.internalError(w, err)
		return
	}
	if req.WWWRedirect != nil {
		if err := s.useWWWRedirect(r.Context(), item); err != nil {
			s.internalError(w, err)
			return
		}
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "domain", &item.ID, item)
	if item.Name != previousHost || req.DNSProviderID != nil || req.WWWRedirect != nil {
		s.requestDomainCertificates(w, r, *item, "domain_update")
	}
	writeJSON(w, stdhttp.StatusOK, item)
}

func (s *Server) handleDeleteDomain(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadDomain(w, r)
	if !ok {
		return
	}
	affectedServices, err := s.services.ListByDomainID(r.Context(), item.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	certificates, err := s.certificates.ListByDomainID(r.Context(), item.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if s.acme != nil && s.acme.NeededByDashboard(r.Context(), certificates) {
		s.handleStoreError(w, fmt.Errorf("%w by the dashboard", store.ErrInUse))
		return
	}
	id := item.ID
	host := normalizeHostname(item.Name)
	if err := s.domains.Delete(r.Context(), id); err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.forgetCertificates(r, certificates)
	if err := s.invalidateServiceHostsForDomain(r.Context(), host, "", affectedServices); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "domain", &id, map[string]any{"id": id})
	w.WriteHeader(stdhttp.StatusNoContent)
}
