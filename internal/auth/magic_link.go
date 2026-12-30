package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type MagicLinkIssueResult struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *Service) IssueMagicLink(ctx context.Context, serviceID uint, ttl time.Duration, meta RequestMetadata, label string) (*MagicLinkIssueResult, error) {
	if serviceID == 0 {
		return nil, ErrInvalidToken
	}
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	token, err := randomCode(16)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	expires := now.Add(ttl)
	item := &domain.LoginToken{
		ServiceID:  &serviceID,
		Email:      strings.ToLower(strings.TrimSpace(label)),
		Token:      hashToken(token),
		Scope:      domain.LoginTokenScopeMagicLink,
		ExpiresAt:  expires,
		RemoteAddr: meta.RemoteAddr,
		UserAgent:  meta.UserAgent,
	}
	if err := s.loginTokens.Create(ctx, item); err != nil {
		return nil, err
	}
	return &MagicLinkIssueResult{Token: token, ExpiresAt: expires}, nil
}

// CheckMagicLink tells whether a link still works, without using it up.
func (s *Service) CheckMagicLink(ctx context.Context, serviceID uint, token, remoteAddr string) error {
	_, err := s.usableMagicLink(ctx, serviceID, token, remoteAddr)
	return err
}

func (s *Service) ConsumeMagicLink(ctx context.Context, serviceID uint, token, remoteAddr string) error {
	item, err := s.usableMagicLink(ctx, serviceID, token, remoteAddr)
	if err != nil {
		return err
	}
	return s.loginTokens.MarkUsed(ctx, item.ID, time.Now().UTC())
}

func (s *Service) usableMagicLink(ctx context.Context, serviceID uint, token, remoteAddr string) (*domain.LoginToken, error) {
	if serviceID == 0 || strings.TrimSpace(token) == "" {
		return nil, ErrInvalidToken
	}
	now := time.Now().UTC()
	if s.isRateLimited(ctx, "magic-consume:"+rateLimitRemoteAddr(remoteAddr), now) {
		return nil, ErrRateLimited
	}
	item, err := s.loginTokens.GetMagicLink(ctx, serviceID, token)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ErrInvalidToken
		}
		return nil, err
	}
	if item.UsedAt != nil {
		return nil, fmt.Errorf("magic link already used")
	}
	if item.ExpiresAt.Before(now) {
		return nil, fmt.Errorf("magic link expired")
	}
	return item, nil
}
