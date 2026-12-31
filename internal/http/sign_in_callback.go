package http

import (
	"errors"
	stdhttp "net/http"
	"strconv"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

func (s *Server) handleOIDCStart(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, err := strconv.ParseUint(firstNonEmpty(r.URL.Query().Get("provider"), "0"), 10, 32)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "provider must be a number")
		return
	}
	startURL, err := s.auth.StartSignIn(w, r, uint(id), r.URL.Query().Get("next"), s.requestSecure(r))
	if err != nil {
		s.writeStartError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"url": startURL})
}

// writeStartError hides from strangers what is wrong with the provider.
func (s *Server) writeStartError(w stdhttp.ResponseWriter, err error) {
	var problem *auth.ProviderError
	switch {
	case errors.Is(err, auth.ErrOIDCDisabled):
		writeError(w, stdhttp.StatusNotFound, "oidc_disabled", "sso is disabled")
	case errors.As(err, &problem):
		s.logger.Warn("sign-in provider cannot be used", "error", err)
		writeError(w, stdhttp.StatusBadGateway, "provider_unreachable", "the sign-in provider cannot be reached")
	default:
		s.internalError(w, err)
	}
}

var signInRefusals = []struct {
	err           error
	status        int
	code, message string
}{
	{auth.ErrOIDCDisabled, stdhttp.StatusNotFound, "oidc_disabled", "sso is disabled"},
	{auth.ErrOIDCStateRejected, stdhttp.StatusUnauthorized, "oidc_state_rejected", "this sign-in took too long or was started in another browser, start it again"},
	{auth.ErrOIDCEmailBlocked, stdhttp.StatusForbidden, "email_domain_not_allowed", "email domain is not allowed for sso"},
	{auth.ErrOIDCEmailUnverified, stdhttp.StatusForbidden, "email_not_verified", "oidc email is not verified"},
	{auth.ErrOIDCNoAccount, stdhttp.StatusForbidden, "no_account", "there is no account for this person"},
	{auth.ErrOIDCNoEmail, stdhttp.StatusForbidden, "no_email", "the provider sent no email address"},
	{auth.ErrOIDCLinkDenied, stdhttp.StatusForbidden, "oidc_link_denied", "oidc account cannot be linked automatically"},
	{auth.ErrOIDCInvited, stdhttp.StatusForbidden, "invitation_open", "this address has an open invitation"},
	{auth.ErrIdentityTaken, stdhttp.StatusConflict, "identity_taken", "one of the two accounts is already connected"},
	{auth.ErrAwaitingApproval, stdhttp.StatusForbidden, "awaiting_approval", "the account waits for approval"},
	{auth.ErrInactiveUser, stdhttp.StatusForbidden, "inactive_user", "user account is inactive"},
	{auth.ErrMFASetupRequired, stdhttp.StatusForbidden, "mfa_setup_required", "admin mfa is required before this account can sign in"},
}

func (s *Server) handleOIDCCallback(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	code := r.URL.Query().Get("code")
	state := r.URL.Query().Get("state")
	if code == "" || state == "" {
		writeError(w, stdhttp.StatusBadRequest, "invalid_callback", "missing code or state")
		return
	}

	secure := s.requestSecure(r)
	answer, err := s.auth.FinishSignIn(r, code, state, s.requestMeta(r), secure)
	details := map[string]any{"email": answer.Email}
	var providerID *uint
	if answer.Provider != nil {
		providerID = &answer.Provider.ID
		details["provider"], details["issuer"] = answer.Provider.Name, answer.Provider.IssuerURL
	}
	if answer.Invitation != nil {
		s.invitationAccepted(r, answer.Invitation, answer.Invited, "provider")
	}
	if err != nil {
		s.writeSignInError(w, r, answer, err, details)
		return
	}

	switch {
	case answer.Test != nil:
		_ = s.audit.LogRequest(r.Context(), r, answer.UserID, "sso_tested", "sign_in_provider", providerID, map[string]any{"provider": answer.Provider.Name, "outcome": answer.Test.Outcome})
		writeJSON(w, stdhttp.StatusOK, map[string]any{"test": answer.Test})
		return
	case answer.Connected:
		_ = s.audit.LogRequest(r.Context(), r, answer.UserID, "sso_connected", "user", answer.UserID, details)
		writeJSON(w, stdhttp.StatusOK, map[string]any{"connected": answer.Provider.Name})
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, answer.UserID, "sso_login_succeeded", "auth", nil, details)
	result := answer.Login
	if result.MFARequired {
		writeJSON(w, stdhttp.StatusOK, map[string]any{
			"requires_mfa":   true,
			"mfa_token":      result.MFAToken,
			"mfa_expires_at": result.MFAExpiresAt,
			"user":           result.User,
			"next":           answer.Next,
		})
		return
	}
	s.auth.SetSessionCookie(w, result.Token, secure)
	s.auth.SetRefreshCookie(w, result.RefreshToken, secure)
	writeJSON(w, stdhttp.StatusOK, map[string]any{"token": s.responseAuthToken(result.Token), "user": result.User, "next": answer.Next})
}

func (s *Server) writeSignInError(w stdhttp.ResponseWriter, r *stdhttp.Request, answer *auth.ProviderAnswer, err error, details map[string]any) {
	details["reason"] = err.Error()
	_ = s.audit.LogRequest(r.Context(), r, answer.UserID, "sso_login_failed", "auth", nil, details)
	for _, refusal := range signInRefusals {
		if errors.Is(err, refusal.err) {
			writeError(w, refusal.status, refusal.code, refusal.message)
			return
		}
	}
	s.logger.Warn("single sign-on failed", "error", err)
	// Only whoever tests a provider can do something about it.
	var problem *auth.ProviderError
	if answer.UserID != nil && errors.As(err, &problem) {
		writeError(w, stdhttp.StatusBadGateway, problem.Code, problem.Message)
		return
	}
	writeError(w, stdhttp.StatusUnauthorized, "oidc_failed", "sso login failed")
}

type connectionResponse struct {
	auth.OfferedProvider
	Connected  bool       `json:"connected"`
	Email      string     `json:"email"`
	LastUsedAt *time.Time `json:"last_used_at"`
}

func (s *Server) handleListMyConnections(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	identities, err := s.auth.SignInProviders().IdentitiesOfUser(r.Context(), *s.currentUserID(r))
	if err != nil {
		s.internalError(w, err)
		return
	}
	items := []connectionResponse{}
	for _, provider := range s.auth.OfferedProviders(r.Context(), nil) {
		item := connectionResponse{OfferedProvider: provider}
		for _, identity := range identities {
			if identity.ProviderID == provider.ID {
				item.Connected, item.Email, item.LastUsedAt = true, identity.Email, identity.LastUsedAt
			}
		}
		items = append(items, item)
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

func (s *Server) handleConnectProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	provider, ok := s.loadSignInProvider(w, r)
	if !ok {
		return
	}
	url, err := s.auth.StartConnect(w, r, provider, *s.currentUserID(r), s.requestSecure(r))
	if err != nil {
		s.writeStartError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"url": url})
}

func (s *Server) handleDisconnectProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	hasPasskey := false
	if s.webauthn != nil {
		passkeys, err := s.webauthn.ListCredentials(r.Context(), user.ID)
		if err != nil {
			s.internalError(w, err)
			return
		}
		hasPasskey = len(passkeys) > 0
	}
	if err := s.auth.Disconnect(r.Context(), user, id, hasPasskey); err != nil {
		if errors.Is(err, auth.ErrLastSignIn) {
			writeError(w, stdhttp.StatusConflict, "last_sign_in", "you could not sign in any more without this provider")
			return
		}
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, &user.ID, "sso_disconnected", "user", &user.ID, map[string]any{"provider_id": id})
	w.WriteHeader(stdhttp.StatusNoContent)
}

// sessionProviders is how somebody signed in this time.
func sessionProviders(session *domain.Session) []uint {
	if session == nil || session.ProviderID == nil {
		return nil
	}
	return []uint{*session.ProviderID}
}

func waitingAccounts(users []domain.User) []map[string]any {
	var names []string
	for _, user := range users {
		if user.AwaitingApproval {
			names = append(names, user.Email)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []map[string]any{{"code": "accounts_waiting", "message": "Accounts wait for approval.", "names": names}}
}
