package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"portlyn/internal/domain"
	"portlyn/internal/locale"
	"portlyn/internal/mail"
)

// NewInvitationToken returns the secret for the link and what the database keeps of it.
func NewInvitationToken() (token, hash string, err error) {
	if token, err = randomSessionID(); err != nil {
		return "", "", err
	}
	return token, HashInvitationToken(token), nil
}

func HashInvitationToken(token string) string {
	return hashToken(strings.TrimSpace(token))
}

// InvitationLink carries the token behind the #, which browsers send to nobody,
// so it does not end up in logs.
func (s *Service) InvitationLink(ctx context.Context, token string) string {
	return s.currentFrontendBaseURL(ctx) + "/invite#" + token
}

func (s *Service) SendInvitation(ctx context.Context, language, email, link string, expiresAt time.Time) error {
	cfg := s.currentSMTPConfig(ctx)
	if !cfg.Enabled {
		return ErrSMTPNotConfigured
	}
	if !locale.Known(language) {
		language = locale.Fallback
	}
	subject := locale.Text(language, "mail.invited")
	if parsed, err := url.Parse(link); err == nil && parsed.Hostname() != "" {
		subject = locale.Text(language, "mail.invitedTo", "host", parsed.Hostname())
	}
	message := locale.Text(language, "mail.linkUntil", "time", expiresAt.UTC().Format("2006-01-02 15:04"))
	var html strings.Builder
	if err := emailTemplate.Execute(&html, map[string]any{"Language": language, "Title": subject, "Link": link, "LinkLabel": locale.Text(language, "setup.accountTitle"), "Lines": []string{message}}); err != nil {
		return err
	}
	if err := mail.Send(cfg, []string{email}, subject, emailText(subject, message, link), html.String()); err != nil {
		return fmt.Errorf("%w: %v", ErrSMTPDeliveryFailed, err)
	}
	return nil
}

func (s *Service) LocalLoginDisabled(ctx context.Context) bool {
	return s.localLoginDisabled(ctx)
}

// SignInInvited opens the first session of an account that was just created.
func (s *Service) SignInInvited(ctx context.Context, user *domain.User, meta RequestMetadata) (*LoginResult, error) {
	result, err := s.completeSuccessfulLogin(ctx, user, meta)
	if err == nil {
		s.observeAuth("invitation", "success")
	}
	return result, err
}

const passkeyForInvitation = "invitation"

// BeginInvited starts a passkey for somebody who has no account yet. The user
// handle is random, because the number of the account is not known before.
func (w *WebAuthnService) BeginInvited(email, displayName string) (*BeginRegistrationResult, error) {
	handle, err := randomSessionID()
	if err != nil {
		return nil, err
	}
	return w.beginRegistration(&webauthnUser{user: &domain.User{Email: email, DisplayName: displayName, WebAuthnHandle: handle}}, passkeyForInvitation)
}

// FinishInvited returns the passkey and the user handle to create the account with.
func (w *WebAuthnService) FinishInvited(sessionID, email string, response *http.Request) (*domain.UserCredential, string, error) {
	entry, ok := w.popSession(sessionID, passkeyForInvitation)
	if !ok {
		return nil, "", errors.New("webauthn: unknown or expired session")
	}
	instance, err := w.instance()
	if err != nil {
		return nil, "", err
	}
	handle := string(entry.Session.UserID)
	credential, err := instance.FinishRegistration(&webauthnUser{user: &domain.User{Email: email, WebAuthnHandle: handle}}, entry.Session, response)
	if err != nil {
		return nil, "", err
	}
	return userCredential(credential), handle, nil
}

func (w *WebAuthnService) beginRegistration(user *webauthnUser, purpose string) (*BeginRegistrationResult, error) {
	instance, err := w.instance()
	if err != nil {
		return nil, err
	}
	options, session, err := instance.BeginRegistration(user, webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
		UserVerification: protocol.VerificationRequired,
	}))
	if err != nil {
		return nil, err
	}
	id, err := randomSessionID()
	if err != nil {
		return nil, err
	}
	w.storeSession(id, webauthnSessionEntry{UserID: user.user.ID, Session: *session, Purpose: purpose})
	return &BeginRegistrationResult{Options: options, SessionID: id, ExpiresAt: time.Now().Add(5 * time.Minute)}, nil
}

func userCredential(credential *webauthn.Credential) *domain.UserCredential {
	return &domain.UserCredential{
		CredentialID:    base64.RawURLEncoding.EncodeToString(credential.ID),
		PublicKey:       base64.StdEncoding.EncodeToString(credential.PublicKey),
		AttestationType: credential.AttestationType,
		AAGUID:          base64.RawURLEncoding.EncodeToString(credential.Authenticator.AAGUID),
		SignCount:       credential.Authenticator.SignCount,
		UserVerified:    credential.Flags.UserVerified,
		BackupEligible:  credential.Flags.BackupEligible,
		BackupState:     credential.Flags.BackupState,
	}
}
