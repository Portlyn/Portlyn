package http

import (
	"errors"
	stdhttp "net/http"
	"slices"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/setup"
	"portlyn/internal/store"
)

const invitationDays = 7

type createInvitationRequest struct {
	Name          string `json:"name" validate:"max=255"`
	Email         string `json:"email" validate:"omitempty,email,max=255"`
	Role          string `json:"role" validate:"required,oneof=admin viewer"`
	GroupIDs      []uint `json:"group_ids" validate:"max=500"`
	ServiceIDs    []uint `json:"service_ids" validate:"max=500"`
	ExpiresInDays int    `json:"expires_in_days" validate:"omitempty,min=1,max=90"`
}

// invitationLinkResponse is the only answer with the link, it cannot be read again.
type invitationLinkResponse struct {
	domain.Invitation
	Link string `json:"link"`
	Mail string `json:"mail"`
}

const (
	mailOff    = "off"
	mailSent   = "sent"
	mailFailed = "failed"
)

func (s *Server) handleListInvitations(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.invitations.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

func (s *Server) handleCreateInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createInvitationRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item := &domain.Invitation{
		Name:        strings.TrimSpace(req.Name),
		Email:       strings.ToLower(strings.TrimSpace(req.Email)),
		Role:        req.Role,
		GroupIDs:    uniqueIDs(req.GroupIDs),
		ServiceIDs:  uniqueIDs(req.ServiceIDs),
		CreatedByID: s.currentUserID(r),
	}
	if item.Name == "" && item.Email == "" {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "a name or an email is needed")
		return
	}
	if !s.invitationsPossible(w, r, item.Email) {
		return
	}
	if item.Email != "" && !s.emailIsFree(w, r, item.Email) {
		return
	}
	for _, id := range item.GroupIDs {
		group, err := s.groups.GetByID(r.Context(), id)
		if err != nil {
			s.handleStoreError(w, err)
			return
		}
		if s.refuseLockedAs(w, r, setup.Groups, id, group.Name) {
			return
		}
	}
	for _, id := range item.ServiceIDs {
		service, err := s.services.GetByID(r.Context(), id)
		if err != nil {
			s.handleStoreError(w, err)
			return
		}
		if !limitedToPeople(*service) {
			writeError(w, stdhttp.StatusConflict, "not_limited", service.Name+" is not limited to some people")
			return
		}
		if s.refuseLockedAs(w, r, setup.Services, id, service.Name) {
			return
		}
	}
	token, hash, err := auth.NewInvitationToken()
	if err != nil {
		s.internalError(w, err)
		return
	}
	days := req.ExpiresInDays
	if days == 0 {
		days = invitationDays
	}
	now := time.Now().UTC()
	item.TokenHash, item.ExpiresAt = hash, now.AddDate(0, 0, days)
	if err := s.invitations.Create(r.Context(), item, now); err != nil {
		if errors.Is(err, store.ErrConflict) {
			writeError(w, stdhttp.StatusConflict, "already_invited", "this email already has an invitation")
			return
		}
		s.internalError(w, err)
		return
	}
	s.logInvitation(r, "invitation_created", item)
	writeJSON(w, stdhttp.StatusCreated, s.deliverInvitation(r, item, token))
}

func (s *Server) handleRenewInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadInvitation(w, r)
	if !ok || !s.invitationsPossible(w, r, item.Email) {
		return
	}
	token, hash, err := auth.NewInvitationToken()
	if err != nil {
		s.internalError(w, err)
		return
	}
	item.TokenHash, item.ExpiresAt, item.CreatedByID = hash, time.Now().UTC().AddDate(0, 0, invitationDays), s.currentUserID(r)
	if err := s.invitations.Renew(r.Context(), item); err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.logInvitation(r, "invitation_renewed", item)
	writeJSON(w, stdhttp.StatusOK, s.deliverInvitation(r, item, token))
}

func (s *Server) handleDeleteInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadInvitation(w, r)
	if !ok {
		return
	}
	if err := s.invitations.Delete(r.Context(), item.ID); err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.logInvitation(r, "invitation_withdrawn", item)
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) loadInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Invitation, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.invitations.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func (s *Server) logInvitation(r *stdhttp.Request, action string, item *domain.Invitation) {
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "invitation", &item.ID, map[string]any{
		"name": item.Name, "email": item.Email, "role": item.Role,
	})
}

// invitationsPossible refuses links that lead nowhere: without passwords only a
// provider that confirms the invited address lets the person in.
func (s *Server) invitationsPossible(w stdhttp.ResponseWriter, r *stdhttp.Request, email string) bool {
	if !s.auth.LocalLoginDisabled(r.Context()) {
		return true
	}
	providers, err := s.auth.ProvidersForInvitation(r.Context(), email)
	if err != nil {
		s.internalError(w, err)
		return false
	}
	if len(providers) > 0 {
		return true
	}
	if email == "" {
		writeError(w, stdhttp.StatusConflict, "email_needed", "signing in with a password is turned off, so an email is needed")
		return false
	}
	writeError(w, stdhttp.StatusConflict, "no_provider_for_invitation", "signing in with a password is turned off and no sign-in provider connects accounts by this email")
	return false
}

func (s *Server) deliverInvitation(r *stdhttp.Request, item *domain.Invitation, token string) invitationLinkResponse {
	response := invitationLinkResponse{Invitation: *item, Link: s.auth.InvitationLink(r.Context(), token), Mail: mailOff}
	if item.Email == "" || !s.auth.CanSendMail(r.Context()) {
		return response
	}
	response.Mail = mailSent
	if err := s.auth.SendInvitation(r.Context(), s.languageOf(r), item.Email, response.Link, item.ExpiresAt); err != nil {
		s.logger.Error("invitation could not be sent", "error", err)
		response.Mail = mailFailed
	}
	return response
}

func (s *Server) emailIsFree(w stdhttp.ResponseWriter, r *stdhttp.Request, email string) bool {
	_, err := s.users.GetByEmail(r.Context(), email)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return true
	case err != nil:
		s.internalError(w, err)
	default:
		writeError(w, stdhttp.StatusConflict, "email_in_use", "email is already in use")
	}
	return false
}

func uniqueIDs(ids []uint) domain.JSONUintSlice {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}
