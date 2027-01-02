package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/setup"
	"portlyn/internal/store"
)

func (s *Server) resolveNodeName(w stdhttp.ResponseWriter, ctx context.Context, name string) (*uint, bool) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return nil, true
	}
	node, err := s.nodes.FindByName(ctx, trimmed)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("node %q not found", trimmed))
		case errors.Is(err, store.ErrConflict):
			writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("node name %q is ambiguous; use node_id", trimmed))
		default:
			s.internalError(w, err)
		}
		return nil, false
	}
	id := node.ID
	return &id, true
}

func (s *Server) handleUpsertDomain(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createDomainRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if !s.dnsProviderExists(w, r, req.DNSProviderID) {
		return
	}
	name := normalizeHostname(req.Name)
	allowlist, blocklist := normalizeStringList(req.IPAllowlist), normalizeStringList(req.IPBlocklist)
	if !s.resolveNetworks(w, r, allowlist, blocklist) {
		return
	}
	if err := proxy.ValidateService(domain.Service{IPAllowlist: allowlist, IPBlocklist: blocklist}); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	existing, err := s.domains.GetByName(r.Context(), name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, err)
		return
	}

	if existing != nil {
		if s.refuseLocked(w, r, setup.Domains, existing.ID) {
			return
		}
		affectedServices, listErr := s.services.ListByDomainID(r.Context(), existing.ID)
		if listErr != nil {
			s.internalError(w, listErr)
			return
		}
		existing.Type = req.Type
		existing.Provider = req.Provider
		existing.Notes = req.Notes
		existing.IPAllowlist = allowlist
		existing.IPBlocklist = blocklist
		if req.DNSProviderID != nil {
			existing.DNSProviderID = req.DNSProviderID
		}
		if req.WWWRedirect != nil {
			existing.WWWRedirect = *req.WWWRedirect
			if err := s.checkWWWRedirect(r.Context(), existing); err != nil {
				writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
				return
			}
		}
		if err := s.domains.Update(r.Context(), existing); err != nil {
			s.internalError(w, err)
			return
		}
		if err := s.invalidateServiceHostsForDomain(r.Context(), name, name, affectedServices); err != nil {
			s.internalError(w, err)
			return
		}
		if req.WWWRedirect != nil {
			if err := s.useWWWRedirect(r.Context(), existing); err != nil {
				s.internalError(w, err)
				return
			}
			s.requestDomainCertificates(w, r, *existing, "domain_upsert")
		}
		_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "upsert", "domain", &existing.ID, existing)
		writeJSON(w, stdhttp.StatusOK, existing)
		return
	}

	item := &domain.Domain{
		Name:          name,
		Type:          req.Type,
		Provider:      req.Provider,
		Notes:         req.Notes,
		IPAllowlist:   allowlist,
		IPBlocklist:   blocklist,
		WWWRedirect:   derefString(req.WWWRedirect),
		DNSProviderID: req.DNSProviderID,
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
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "upsert", "domain", &item.ID, item)
	if req.AutoCertificate == nil || *req.AutoCertificate {
		s.requestDomainCertificates(w, r, *item, "domain_upsert")
	}
	writeJSON(w, stdhttp.StatusCreated, item)
}

func (s *Server) handleUpsertService(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createServiceRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if _, err := s.domains.GetByID(r.Context(), req.DomainID); err != nil {
		s.handleStoreError(w, err)
		return
	}
	subdomain, err := domain.NormalizeSubdomain(req.Subdomain)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}

	s.routes.Lock()
	defer s.routes.Unlock()
	existing, findErr := s.services.FindByRoute(r.Context(), req.DomainID, subdomain, req.Path)
	if findErr != nil && !errors.Is(findErr, store.ErrNotFound) {
		s.internalError(w, findErr)
		return
	}

	var existingConfig domain.JSONObject
	if existing != nil {
		if s.refuseLocked(w, r, setup.Services, existing.ID) {
			return
		}
		if link, err := s.labelLink(r.Context(), existing.ID); err != nil {
			s.internalError(w, err)
			return
		} else if link != nil {
			writeError(w, stdhttp.StatusConflict, "set_by_label", fmt.Sprintf("the labels of the container %s decide this", link.Name))
			return
		}
		existingConfig = existing.AccessMethodConfig
	}
	item := buildServiceFromCreateRequest(req, subdomain, existingConfig)
	item.AllowedUsers = s.knownUsers(r, req.AccessPolicy.AllowedUsers)
	if item.NodeID == nil && strings.TrimSpace(req.Node) != "" {
		nodeID, ok := s.resolveNodeName(w, r.Context(), req.Node)
		if !ok {
			return
		}
		item.NodeID = nodeID
	}
	var current []domain.ServiceTarget
	if existing != nil {
		current, item.Delivery = existing.AllTargets(), existing.Delivery
	}
	if !s.applyTargetFields(w, r.Context(), item, current, req.serviceTargetFields) {
		return
	}
	if err := validateTarget(*item); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if err := validateUpstreamCAPEM(item.UpstreamCAPEM); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	if !s.resolveNetworks(w, r, serviceAddressLists(*item)...) {
		return
	}
	if err := validateServiceSettings(*item); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	var before placeRules
	if existing != nil {
		before = placeRulesOf(*existing)
	}
	if !s.checkPlaceRules(w, before, placeRulesOf(*item)) {
		return
	}
	loginHosts, loginErr := domain.NormalizeLoginHosts(item.LoginHosts)
	if loginErr != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", loginErr.Error())
		return
	}
	item.LoginHosts = loginHosts

	if existing != nil {
		item.ID = existing.ID
	}
	if !s.referencesExist(w, r, item.NodeID, req.ServiceGroupIDs, nil) || !s.routeIsFree(w, r, *item, existing) {
		return
	}

	created := existing == nil
	if existing != nil {
		item.CreatedAt = existing.CreatedAt
		item.DeploymentRevision = existing.DeploymentRevision
		item.LastDeployedAt = existing.LastDeployedAt
		item.Enabled = existing.Enabled
		if err := s.services.UpdateWithTargetsAndPeople(r.Context(), item); err != nil {
			s.internalError(w, err)
			return
		}
	} else {
		if err := s.services.Create(r.Context(), item); err != nil {
			s.internalError(w, err)
			return
		}
	}
	if err := s.services.ReplaceServiceGroups(r.Context(), item.ID, req.ServiceGroupIDs); err != nil {
		s.internalError(w, err)
		return
	}
	if err := s.linkContainer(r.Context(), item, req.Container); err != nil {
		s.internalError(w, err)
		return
	}

	deployed, err := s.proxy.ApplyServiceChange(r.Context(), item.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "upsert", "service", &deployed.ID, auditedService(*deployed))
	s.requestServiceCertificate(r, *deployed)

	status := stdhttp.StatusOK
	if created {
		status = stdhttp.StatusCreated
	}
	writeJSON(w, status, serviceResponse(*deployed, s.evaluateServiceHealth(r.Context(), *deployed), s.certInfoForService(r.Context(), *deployed)))
}
