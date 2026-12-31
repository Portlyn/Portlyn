package http

import (
	"encoding/json"
	"errors"
	stdhttp "net/http"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const invitationRateLimit = 30

type openInvitationRequest struct {
	Token string `json:"token" validate:"required,min=16,max=128"`
}

type invitedPerson struct {
	Token       string `json:"token" validate:"required,min=16,max=128"`
	Email       string `json:"email" validate:"omitempty,email,max=255"`
	DisplayName string `json:"display_name" validate:"max=255"`
}

type acceptInvitationRequest struct {
	invitedPerson
	Password string `json:"password" validate:"required,min=8"`
}

type acceptWithPasskeyRequest struct {
	invitedPerson
	SessionID  string          `json:"session_id" validate:"required,max=128"`
	Credential json.RawMessage `json:"credential" validate:"required"`
}

func (s *Server) handleOpenInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req openInvitationRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item, ok := s.openInvitation(w, r, req.Token)
	if !ok {
		return
	}
	providers, err := s.auth.ProvidersForInvitation(r.Context(), item.Email)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"name": item.Name, "email": item.Email, "expires_at": item.ExpiresAt, "providers": providers})
}

func (s *Server) handleAcceptInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req acceptInvitationRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	// bcrypt does not take more.
	if len(req.Password) > 72 {
		writeError(w, stdhttp.StatusBadRequest, "password_too_long", "use a shorter password")
		return
	}
	item, user, ok := s.invitedUser(w, r, req.invitedPerson)
	if !ok {
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.internalError(w, err)
		return
	}
	user.PasswordHash = hash
	s.acceptInvitation(w, r, item, user, nil)
}

func (s *Server) handleBeginInvitationPasskey(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req invitedPerson
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	_, user, ok := s.invitedUser(w, r, req)
	if !ok {
		return
	}
	if s.webauthn == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "webauthn_unavailable", "")
		return
	}
	result, err := s.webauthn.BeginInvited(user.Email, user.DisplayName)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "webauthn_error", err.Error())
		return
	}
	writeJSON(w, stdhttp.StatusOK, result)
}

func (s *Server) handleFinishInvitationPasskey(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req acceptWithPasskeyRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item, user, ok := s.invitedUser(w, r, req.invitedPerson)
	if !ok {
		return
	}
	if s.webauthn == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "webauthn_unavailable", "")
		return
	}
	response, err := auth.ParseClientResponseRequest(string(req.Credential))
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "webauthn_error", err.Error())
		return
	}
	credential, handle, err := s.webauthn.FinishInvited(req.SessionID, user.Email, response)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "webauthn_error", err.Error())
		return
	}
	user.WebAuthnHandle = handle
	s.acceptInvitation(w, r, item, user, credential)
}

// openInvitation answers the same for links that never existed, ran out, were
// withdrawn or used.
func (s *Server) openInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request, token string) (*domain.Invitation, bool) {
	if !s.enforceNodeRateLimit(w, r, "invitation", invitationRateLimit, s.cfg.AuthRateLimit.Window) {
		return nil, false
	}
	item, err := s.invitations.GetOpen(r.Context(), auth.HashInvitationToken(token), time.Now())
	if errors.Is(err, store.ErrNotFound) {
		writeInvitationOver(w)
		return nil, false
	}
	if err != nil {
		s.internalError(w, err)
		return nil, false
	}
	return item, s.invitationsPossible(w, r, item.Email)
}

func writeInvitationOver(w stdhttp.ResponseWriter) {
	writeError(w, stdhttp.StatusNotFound, "invitation_over", "this invitation is no longer valid")
}

// invitedUser is the account as it will be created. An address that the admin
// has chosen cannot be replaced by the person.
func (s *Server) invitedUser(w stdhttp.ResponseWriter, r *stdhttp.Request, req invitedPerson) (*domain.Invitation, *domain.User, bool) {
	item, ok := s.openInvitation(w, r, req.Token)
	if !ok {
		return nil, nil, false
	}
	if s.auth.LocalLoginDisabled(r.Context()) {
		writeError(w, stdhttp.StatusConflict, "local_login_disabled", "signing in with a password is turned off")
		return nil, nil, false
	}
	email := item.Email
	if email == "" {
		email = strings.ToLower(strings.TrimSpace(req.Email))
	}
	if email == "" {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "an email is needed")
		return nil, nil, false
	}
	if !s.emailIsFree(w, r, email) {
		return nil, nil, false
	}
	return item, &domain.User{
		Email:        email,
		DisplayName:  strings.TrimSpace(req.DisplayName),
		Role:         item.Role,
		Active:       true,
		AuthProvider: domain.AuthProviderLocal,

		EmailSelfChosen: item.Email == "",
	}, true
}

func (s *Server) acceptInvitation(w stdhttp.ResponseWriter, r *stdhttp.Request, item *domain.Invitation, user *domain.User, credential *domain.UserCredential) {
	err := s.invitations.Accept(r.Context(), item, user, credential, time.Now())
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeInvitationOver(w)
		return
	case errors.Is(err, store.ErrConflict):
		writeError(w, stdhttp.StatusConflict, "email_in_use", "email is already in use")
		return
	case err != nil:
		s.internalError(w, err)
		return
	}
	method := "password"
	if credential != nil {
		method = "passkey"
	}
	s.invitationAccepted(r, item, user, method)
	result, err := s.auth.SignInInvited(r.Context(), user, s.requestMeta(r))
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.writeLoginResult(w, r, result)
}

func (s *Server) invitationAccepted(r *stdhttp.Request, item *domain.Invitation, user *domain.User, method string) {
	for _, id := range item.ServiceIDs {
		service, err := s.services.GetByID(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err == nil {
			err = s.proxy.InvalidateHost(r.Context(), domain.ServiceHost(*service))
		}
		if err != nil {
			s.logger.Error("services of a new user are not up to date yet", "error", err)
		}
	}
	_ = s.audit.LogRequest(r.Context(), r, &user.ID, "invitation_accepted", "user", &user.ID, map[string]any{
		"email": user.Email, "role": user.Role, "invitation_id": item.ID, "method": method,
	})
}
