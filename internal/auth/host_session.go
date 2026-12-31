package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const (
	hostSessionTokenType  = "host_session"
	sessionBridgeSubject  = "session_bridge"
	hostSessionKeyContext = "portlyn host session v1"

	// The row of the session decides on every request, so the cookie only has to
	// outlive it. Browsers cap cookies at 400 days.
	hostSessionTTL = 400 * 24 * time.Hour

	hostSessionTouchInterval = time.Minute
	hostSessionClockSkew     = 5 * time.Minute
)

// SessionBridgeClaims travel in an address, which ends up in the history and in
// logs. They must not contain anything that works after the token was used.
type SessionBridgeClaims struct {
	UserID    uint   `json:"user_id"`
	SessionID uint   `json:"session_id"`
	Host      string `json:"host"`
	jwt.RegisteredClaims
}

type HostSessionClaims struct {
	UserID    uint   `json:"user_id"`
	SessionID uint   `json:"session_id"`
	TokenType string `json:"typ"`
	jwt.RegisteredClaims
}

func (s *Service) SetSessionCookieForHost(w http.ResponseWriter, token, host string, secure bool) {
	host = strings.TrimSpace(host)
	if host != "" {
		http.SetCookie(w, &http.Cookie{
			Name:     SessionCookieName,
			Value:    "",
			Path:     "/",
			Domain:   host,
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			Secure:   secure,
			MaxAge:   -1,
		})
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   int(s.hostTokenTTL().Seconds()),
	})
}

func (s *Service) IssueSessionBridgeToken(user *domain.User, session *domain.Session, host string) (string, error) {
	host = normalizeBridgeHost(host)
	if user == nil || user.ID == 0 || host == "" {
		return "", ErrInvalidToken
	}
	if s.sessions != nil && session == nil {
		return "", ErrInvalidToken
	}
	sessionID := uint(0)
	if session != nil {
		sessionID = session.ID
	}
	jti, err := randomSessionID()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, SessionBridgeClaims{
		UserID:    user.ID,
		SessionID: sessionID,
		Host:      host,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			Issuer:    s.issuer,
			Subject:   sessionBridgeSubject,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(2 * time.Minute)),
		},
	})
	return token.SignedString(s.sessionBridgeSecret)
}

func (s *Service) hostTokenTTL() time.Duration {
	if s.sessions == nil {
		return s.tokenTTL
	}
	return hostSessionTTL
}

func (s *Service) hostSessionSecret() []byte {
	mac := hmac.New(sha256.New, s.jwtSigningSecret)
	mac.Write([]byte(hostSessionKeyContext))
	return mac.Sum(nil)
}

func (s *Service) IssueHostSessionToken(claims *SessionBridgeClaims) (string, error) {
	jti, err := randomSessionID()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, HostSessionClaims{
		UserID:    claims.UserID,
		SessionID: claims.SessionID,
		TokenType: hostSessionTokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			Issuer:    s.issuer,
			Subject:   fmt.Sprintf("%d", claims.UserID),
			Audience:  jwt.ClaimStrings{claims.Host},
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(s.hostTokenTTL())),
		},
	})
	return token.SignedString(s.hostSessionSecret())
}

func (s *Service) parseHostSessionToken(tokenString, host string) (*HostSessionClaims, error) {
	host = normalizeBridgeHost(host)
	if host == "" {
		return nil, ErrInvalidToken
	}
	token, err := jwt.ParseWithClaims(tokenString, &HostSessionClaims{}, func(token *jwt.Token) (any, error) {
		if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
		}
		return s.hostSessionSecret(), nil
	}, jwt.WithAudience(host), jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*HostSessionClaims)
	if !ok || !token.Valid || claims.TokenType != hostSessionTokenType || claims.UserID == 0 {
		return nil, ErrInvalidToken
	}
	return claims, nil
}

func (s *Service) AuthenticateHostSessionToken(ctx context.Context, tokenString, host string) (*domain.User, []uint, *domain.Session, error) {
	claims, err := s.parseHostSessionToken(tokenString, host)
	if err != nil {
		return nil, nil, nil, ErrInvalidToken
	}
	session, err := s.hostSessionFor(ctx, claims)
	if err != nil {
		return nil, nil, nil, err
	}
	if user, groupIDs, ok := s.getCachedAuthResult(ctx, tokenString); ok {
		if user == nil || !user.Active {
			return nil, nil, nil, ErrInactiveUser
		}
		return user, groupIDs, session, nil
	}
	user, err := s.GetUser(ctx, claims.UserID)
	if err != nil {
		return nil, nil, nil, err
	}
	if !user.Active {
		return nil, nil, nil, ErrInactiveUser
	}
	groupIDs, err := s.GetUserGroupIDs(ctx, user.ID)
	if err != nil {
		return nil, nil, nil, err
	}
	s.storeCachedAuthResult(tokenString, user, groupIDs, claims.ExpiresAt)
	return user, groupIDs, session, nil
}

func (s *Service) hostSessionFor(ctx context.Context, claims *HostSessionClaims) (*domain.Session, error) {
	if s.sessions == nil {
		return nil, nil
	}
	if claims.SessionID == 0 {
		return nil, ErrInvalidToken
	}
	session, err := s.sessions.GetByID(ctx, claims.SessionID)
	if store.Trouble(err) != "" {
		return nil, err
	}
	if err != nil || session.UserID != claims.UserID {
		return nil, ErrInvalidToken
	}
	// A new database counts its sessions from one again.
	if claims.IssuedAt == nil || claims.IssuedAt.Add(hostSessionClockSkew).Before(session.CreatedAt) {
		return nil, ErrInvalidToken
	}
	if session.RevokedAt != nil {
		return nil, ErrSessionRevoked
	}
	now := time.Now().UTC()
	if session.ExpiresAt.Before(now) {
		return nil, ErrRefreshExpired
	}
	if session.LastSeenAt == nil || now.Sub(*session.LastSeenAt) >= hostSessionTouchInterval {
		if err := s.sessions.Extend(ctx, session.ID, now, now.Add(s.refreshTokenTTL)); errors.Is(err, store.ErrNotFound) {
			return nil, ErrSessionRevoked
		}
	}
	return session, nil
}

// AuthenticateHostRequest leaves it to the cookie when the Authorization header
// belongs to the app behind the proxy.
func (s *Service) AuthenticateHostRequest(ctx context.Context, r *http.Request, host string) (*domain.User, []uint, *domain.Session, error) {
	if bearer := bearerTokenFromHeader(r.Header.Get("Authorization")); bearer != "" {
		if user, groupIDs, session, err := s.authenticateHostBearer(ctx, bearer, host); err == nil {
			return user, groupIDs, session, nil
		}
	}
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return nil, nil, nil, ErrInvalidToken
	}
	return s.AuthenticateHostSessionToken(ctx, strings.TrimSpace(cookie.Value), host)
}

func (s *Service) authenticateHostBearer(ctx context.Context, bearer, host string) (*domain.User, []uint, *domain.Session, error) {
	if s.apiTokens != nil && LooksLikeAPIToken(bearer) {
		return s.authenticateAPIToken(ctx, bearer)
	}
	if user, groupIDs, session, err := s.AuthenticateHostSessionToken(ctx, bearer, host); err == nil {
		return user, groupIDs, session, nil
	}
	return s.AuthenticateAccessToken(ctx, bearer)
}

func (s *Service) IsPortlynCredential(token string) bool {
	token = strings.TrimSpace(token)
	if token == "" {
		return false
	}
	if LooksLikeAPIToken(token) || LooksLikeServiceKey(token) {
		return true
	}
	// Apps send headers of any length, only the shape of a token is worth a look.
	if strings.Count(token, ".") != 2 {
		return false
	}
	for _, key := range [][]byte{s.jwtSigningSecret, s.hostSessionSecret()} {
		_, err := jwt.Parse(token, func(token *jwt.Token) (any, error) {
			if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
			}
			return key, nil
		}, jwt.WithoutClaimsValidation())
		if err == nil {
			return true
		}
	}
	return false
}

func (s *Service) ParseSessionBridgeToken(tokenString string) (*SessionBridgeClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &SessionBridgeClaims{}, func(token *jwt.Token) (any, error) {
		if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
		}
		return s.sessionBridgeSecret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*SessionBridgeClaims)
	if !ok || !token.Valid || claims.Subject != sessionBridgeSubject || claims.UserID == 0 {
		return nil, ErrInvalidToken
	}
	return claims, nil
}
