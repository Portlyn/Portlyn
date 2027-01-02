package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"portlyn/internal/access"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type sharedLinkRequest struct {
	Name string `json:"name" validate:"omitempty,max=100"`
	// ExpiresAt is nil for a link without an end.
	ExpiresAt *time.Time `json:"expires_at"`
	// MaxUses is one when missing, and zero for a link without a limit.
	MaxUses *int `json:"max_uses" validate:"omitempty,gte=0,lte=1000"`
}

type sharedLinkResponse struct {
	domain.SharedLink
	URL string `json:"url"`
}

type visitResponse struct {
	domain.Visit
	// Own marks the browser that asks.
	Own bool `json:"own"`
}

func (s *Server) handleListSharedLinks(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.loadService(w, r)
	if !ok {
		return
	}
	links, err := s.auth.SharedLinks(r.Context(), service.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, links)
}

func (s *Server) handleCreateSharedLink(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.loadSharedService(w, r)
	if !ok {
		return
	}
	var req sharedLinkRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	link := &domain.SharedLink{ServiceID: service.ID, Name: strings.TrimSpace(req.Name), MaxUses: 1}
	if req.MaxUses != nil {
		link.MaxUses = *req.MaxUses
	}
	if req.ExpiresAt != nil {
		expiresAt := req.ExpiresAt.UTC()
		if !expiresAt.After(time.Now()) {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", "the link has to end in the future")
			return
		}
		link.ExpiresAt = &expiresAt
	}
	token, err := s.auth.CreateSharedLink(r.Context(), link)
	if err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "magic_link_issued", "service", &service.ID, map[string]any{
		"link_id":    link.ID,
		"name":       link.Name,
		"expires_at": link.ExpiresAt,
		"max_uses":   link.MaxUses,
	})
	writeJSON(w, stdhttp.StatusCreated, sharedLinkResponse{SharedLink: *link, URL: s.sharedLinkURL(r, service, token)})
}

func (s *Server) handleEndSharedLink(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	serviceID, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	linkID, ok := s.parseIDParam(w, r, "linkId")
	if !ok {
		return
	}
	link, err := s.auth.EndSharedLink(r.Context(), serviceID, linkID)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "shared_link_ended", "service", &serviceID, map[string]any{
		"link_id": link.ID,
		"name":    link.Name,
		"uses":    link.Uses,
	})
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleListVisits(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.loadService(w, r)
	if !ok {
		return
	}
	visits, err := s.auth.Visits(r.Context(), service.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	own := uint(0)
	if session, ok := auth.SessionFromContext(r.Context()); ok && session != nil {
		own = session.ID
	}
	accounts := map[uint]bool{}
	items := make([]visitResponse, 0, len(visits))
	for _, visit := range visits {
		allowed, err := s.visitAllowed(r.Context(), *service, visit, accounts)
		if err != nil {
			s.internalError(w, err)
			return
		}
		if allowed {
			items = append(items, visitResponse{Visit: visit, Own: visit.SessionID != nil && *visit.SessionID == own})
		}
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

// visitAllowed compares a visit with the settings of today, a new PIN for
// example keeps everybody out who came with the old one. A lockdown leaves the
// list alone, so that visits can still be ended.
func (s *Server) visitAllowed(ctx context.Context, service domain.Service, visit domain.Visit, accounts map[uint]bool) (bool, error) {
	terms, _ := access.Of(service)
	switch visit.Method {
	case domain.VisitMethodLink:
		return !terms.AccountsOnly, nil
	case domain.AccessMethodPIN:
		return terms.Method == visit.Method && visit.PINFingerprint == s.auth.PINFingerprint(stringValueFromAny(terms.Config["pin_hash"])), nil
	case domain.AccessMethodEmailCode:
		return terms.Method == visit.Method && validateRouteEmailDomain(visit.Email, terms.Config) == nil, nil
	case domain.VisitMethodKey:
		return !terms.AccountsOnly && terms.AsksToSignIn(), nil
	case domain.VisitMethodCertificate:
		if demand := terms.CertificateDemand(); demand != domain.ClientCertOnly && demand != domain.ClientCertAccepted {
			return false, nil
		}
		if terms.Policy.AccessMode != domain.AccessModeRestricted {
			return true, nil
		}
		terms.Method = domain.AccessMethodSession
	case domain.VisitMethodDevice:
		if !terms.DeviceSignIn || terms.Method != domain.AccessMethodSession {
			return false, nil
		}
	}
	if visit.UserID == nil || terms.Method != domain.AccessMethodSession && terms.Method != domain.AccessMethodOIDCOnly {
		return false, nil
	}
	if allowed, known := accounts[*visit.UserID]; known {
		return allowed, nil
	}
	user, err := s.users.GetByID(ctx, *visit.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	groupIDs, err := s.auth.GetUserGroupIDs(ctx, user.ID)
	if err != nil {
		return false, err
	}
	allowed := user.Active && accessThrough(user, groupIDs, s.auth.ConnectedProviders(ctx, user.ID), terms) != ""
	accounts[user.ID] = allowed
	return allowed, nil
}

func (s *Server) handleEndVisit(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	serviceID, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	visit, err := s.auth.EndVisit(r.Context(), serviceID, chi.URLParam(r, "visitId"))
	if errors.Is(err, auth.ErrVisitHasSource) {
		writeError(w, stdhttp.StatusConflict, "visit_has_source", err.Error())
		return
	}
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "visit_ended", "service", &serviceID, map[string]any{
		"method":      visit.Method,
		"email":       visit.Email,
		"link_id":     visit.LinkID,
		"remote_addr": visit.RemoteAddr,
	})
	w.WriteHeader(stdhttp.StatusNoContent)
}
