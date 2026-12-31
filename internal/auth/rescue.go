package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/rate"
	"portlyn/internal/store"
)

// RescueTTL is how long a link from "portlyn rescue" works.
const RescueTTL = 15 * time.Minute

// NewRescueToken replaces earlier links for this admin.
func NewRescueToken(ctx context.Context, tokens *store.LoginTokenStore, user *domain.User) (string, error) {
	now := time.Now().UTC()
	if err := tokens.InvalidateOutstandingByUserScope(ctx, user.ID, domain.LoginTokenScopeRescue, now); err != nil {
		return "", err
	}
	token := rand.Text()
	return token, tokens.Create(ctx, &domain.LoginToken{
		UserID:    &user.ID,
		Email:     user.Email,
		Token:     hashToken(token),
		Scope:     domain.LoginTokenScopeRescue,
		ExpiresAt: now.Add(RescueTTL),
	})
}

// Rescue sets a new password, removes the second factor and signs the admin in.
func (s *Service) Rescue(ctx context.Context, token, password string, meta RequestMetadata) (*LoginResult, error) {
	limits := []attemptLimit{{key: "rescue:" + rate.ClientNetwork(rateLimitRemoteAddr(meta.RemoteAddr)), limit: s.rateLimit.LoginAttempts}}
	if !s.countAttempt(ctx, limits) {
		s.observeAuth("rescue", "rate_limited")
		return nil, ErrRateLimited
	}
	item, err := s.loginTokens.GetValidTokenByScope(ctx, "", token, domain.LoginTokenScopeRescue, nil)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	now := time.Now().UTC()
	if err != nil || item.UserID == nil || item.UsedAt != nil || !item.ExpiresAt.After(now) {
		s.observeAuth("rescue", "invalid_token")
		return nil, ErrInvalidToken
	}
	user, err := s.users.GetByID(ctx, *item.UserID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && user.Role != domain.RoleAdmin) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, err
	}
	if err := s.loginTokens.RedeemRescue(ctx, item.ID, user.ID, hash, now); err != nil {
		if errors.Is(err, store.ErrAlreadyUsed) {
			return nil, ErrInvalidToken
		}
		return nil, err
	}
	s.InvalidateUser(user.ID)
	s.forgetAttempt(ctx, limits)
	if user, err = s.users.GetByID(ctx, user.ID); err != nil {
		return nil, err
	}
	s.observeAuth("rescue", "success")
	return s.completeSuccessfulLogin(ctx, user, meta)
}
