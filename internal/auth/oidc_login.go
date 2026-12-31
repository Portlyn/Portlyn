package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// StartOIDC ties the sign-in to the browser that starts it. Otherwise a prepared
// link could sign somebody in to the account of a stranger.
func (s *Service) StartOIDC(w http.ResponseWriter, r *http.Request, next string, secure bool) (string, error) {
	authenticator, err := s.getOIDCAuthenticator(r.Context())
	if err != nil {
		return "", err
	}
	// Tabs share the value, so each of them can finish.
	browser := oidcBrowser(r, secure)
	if browser == "" {
		if browser, err = randomCode(32); err != nil {
			return "", err
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oidcCookieName(secure),
		Value:    browser,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   int(oidcStateTTL.Seconds()),
	})
	return authenticator.StartURL(next, browser)
}

// The prefix keeps services on neighbouring subdomains from setting this cookie.
func oidcCookieName(secure bool) string {
	if secure {
		return "__Host-portlyn_oidc"
	}
	return "portlyn_oidc"
}

func oidcBrowser(r *http.Request, secure bool) string {
	cookie, err := r.Cookie(oidcCookieName(secure))
	if err != nil {
		return ""
	}
	return cookie.Value
}

func (s *Service) CompleteOIDC(r *http.Request, code, state string, meta RequestMetadata, secure bool) (*LoginResult, map[string]any, string, error) {
	ctx := r.Context()
	authenticator, err := s.getOIDCAuthenticator(ctx)
	if err != nil {
		return nil, nil, "", err
	}

	claims, next, err := authenticator.Exchange(ctx, code, state, oidcBrowser(r, secure))
	if err != nil {
		return nil, nil, "", err
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	if authenticator.cfg.RequireVerifiedEmail && !claims.EmailVerified {
		return nil, map[string]any{"email": email, "next": next}, next, ErrOIDCEmailUnverified
	}
	if err := authenticator.ValidateAllowedEmailDomain(email); err != nil {
		return nil, map[string]any{"email": email, "next": next}, next, err
	}

	user, err := s.findOrCreateOIDCUser(ctx, claims, authenticator)
	if err != nil {
		return nil, nil, next, err
	}
	if !user.Active {
		return nil, nil, next, ErrInactiveUser
	}

	result, err := s.completePrimaryLogin(ctx, user, meta)
	if err != nil {
		return nil, nil, next, err
	}
	return result, map[string]any{
		"email":    user.Email,
		"issuer":   authenticator.Issuer(),
		"provider": authenticator.ProviderLabel(),
		"next":     next,
	}, next, nil
}

func (s *Service) findOrCreateOIDCUser(ctx context.Context, claims *OIDCIdentity, authenticator *OIDCAuthenticator) (*domain.User, error) {
	ref := strings.TrimSpace(claims.Subject)
	if ref == "" {
		return nil, ErrOIDCLinkDenied
	}
	email := strings.ToLower(strings.TrimSpace(claims.Email))
	role := domain.RoleViewer
	if authenticator.IsAdmin(claims.Claims, claims.AccessClaims) {
		role = domain.RoleAdmin
	}

	if ref != "" {
		user, err := s.users.GetByProviderRef(ctx, domain.AuthProviderOIDC, ref)
		if err == nil {
			user.Email = email
			user.Username = claims.PreferredUsername
			user.DisplayName = oidcDisplayName(claims)
			user.AuthIssuer = authenticator.Issuer()
			columns := map[string]any{
				"email":             email,
				"username":          claims.PreferredUsername,
				"display_name":      oidcDisplayName(claims),
				"auth_provider":     domain.AuthProviderOIDC,
				"auth_provider_ref": ref,
				"auth_issuer":       authenticator.Issuer(),
			}
			changed, err := s.applyOIDCRole(ctx, authenticator, user, role)
			if err != nil {
				return nil, err
			}
			if changed {
				columns["role"] = role
			}
			if err := s.users.UpdateColumns(ctx, user.ID, columns); err != nil {
				return nil, err
			}
			s.InvalidateUser(user.ID)
			if err := s.withdrawAdminGrants(ctx, user, changed); err != nil {
				return nil, err
			}
			user.AuthProvider = domain.AuthProviderOIDC
			user.AuthProviderRef = ref
			return user, nil
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}

	if email != "" {
		user, err := s.users.GetByEmail(ctx, email)
		if err == nil {
			if !claims.EmailVerified {
				return nil, ErrOIDCLinkDenied
			}
			if user.AuthProvider == domain.AuthProviderLocal && !authenticator.cfg.AllowEmailLinking {
				return nil, ErrOIDCLinkDenied
			}
			// Nobody has checked that the address belongs to whoever knows the password.
			if user.EmailSelfChosen {
				return nil, ErrOIDCLinkDenied
			}
			if user.AuthProvider == domain.AuthProviderOIDC && user.AuthProviderRef != "" && ref != "" && user.AuthProviderRef != ref {
				return nil, ErrOIDCLinkDenied
			}
			user.DisplayName = oidcDisplayName(claims)
			user.Username = claims.PreferredUsername
			if user.AuthProvider == "" || user.AuthProvider == domain.AuthProviderLocal {
				user.AuthProvider = domain.AuthProviderOIDC
				user.AuthProviderRef = ref
			}
			user.AuthIssuer = authenticator.Issuer()
			fields := []string{"display_name", "username", "auth_provider", "auth_provider_ref", "auth_issuer"}
			changed, err := s.applyOIDCRole(ctx, authenticator, user, role)
			if err != nil {
				return nil, err
			}
			if changed {
				fields = append(fields, "role")
			}
			if err := s.users.UpdateFields(ctx, user, fields...); err != nil {
				return nil, err
			}
			s.InvalidateUser(user.ID)
			if err := s.withdrawAdminGrants(ctx, user, changed); err != nil {
				return nil, err
			}
			return user, nil
		}
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}

	user := &domain.User{
		Email:           email,
		Role:            role,
		Active:          true,
		AuthProvider:    domain.AuthProviderOIDC,
		AuthProviderRef: ref,
		AuthIssuer:      authenticator.Issuer(),
		DisplayName:     oidcDisplayName(claims),
		Username:        claims.PreferredUsername,
	}
	if err := s.users.Create(ctx, user); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *Service) withdrawAdminGrants(ctx context.Context, user *domain.User, roleChanged bool) error {
	if !roleChanged || user.Role == domain.RoleAdmin {
		return nil
	}
	return s.users.WithdrawGrants(ctx, user.ID, true, time.Now())
}

func oidcDisplayName(claims *OIDCIdentity) string {
	if name := strings.TrimSpace(claims.Name); name != "" {
		return name
	}
	if username := strings.TrimSpace(claims.PreferredUsername); username != "" {
		return username
	}
	if email := strings.TrimSpace(claims.Email); email != "" {
		if at := strings.IndexByte(email, '@'); at > 0 {
			return email[:at]
		}
		return email
	}
	return ""
}

func (s *Service) applyOIDCRole(ctx context.Context, authenticator *OIDCAuthenticator, user *domain.User, role string) (bool, error) {
	if !authenticator.mapsRoles() || user.Role == role {
		return false, nil
	}
	if user.Role == domain.RoleAdmin && user.Active {
		others, err := s.users.CountActiveAdmins(ctx, &user.ID)
		if err != nil {
			return false, err
		}
		if others == 0 {
			slog.Warn("single sign-on would remove the last admin, role kept", "user_id", user.ID)
			return false, nil
		}
	}
	slog.Warn("oidc role change applied on login",
		"user_id", user.ID,
		"email", user.Email,
		"old_role", user.Role,
		"new_role", role,
	)
	user.Role = role
	return true, nil
}
