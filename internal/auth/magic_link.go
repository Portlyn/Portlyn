package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type MagicLinkIssueResult struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CreateSharedLink returns the token that belongs into the address. Only its
// hash is kept.
func (s *Service) CreateSharedLink(ctx context.Context, link *domain.SharedLink) (string, error) {
	if link.ServiceID == 0 || s.visits == nil {
		return "", ErrInvalidToken
	}
	token, err := randomCode(16)
	if err != nil {
		return "", err
	}
	link.TokenHash = hashToken(token)
	return token, s.visits.CreateLink(ctx, link)
}

// IssueMagicLink makes a link for one person.
func (s *Service) IssueMagicLink(ctx context.Context, serviceID uint, ttl time.Duration, name string) (*MagicLinkIssueResult, error) {
	expiresAt := time.Now().UTC().Add(ttl)
	token, err := s.CreateSharedLink(ctx, &domain.SharedLink{ServiceID: serviceID, Name: strings.TrimSpace(name), MaxUses: 1, ExpiresAt: &expiresAt})
	if err != nil {
		return nil, err
	}
	return &MagicLinkIssueResult{Token: token, ExpiresAt: expiresAt}, nil
}

func (s *Service) SharedLinks(ctx context.Context, serviceID uint) ([]domain.SharedLink, error) {
	return s.visits.Links(ctx, serviceID, time.Now().UTC())
}

func (s *Service) EndSharedLink(ctx context.Context, serviceID, id uint) (*domain.SharedLink, error) {
	return s.visits.EndLink(ctx, serviceID, id, time.Now().UTC())
}

// CheckMagicLink tells whether a link still works, without using it up.
func (s *Service) CheckMagicLink(ctx context.Context, serviceID uint, token, remoteAddr string) error {
	link, err := s.sharedLink(ctx, serviceID, token, remoteAddr)
	if err != nil {
		return err
	}
	if link.MaxUses > 0 && link.Uses >= link.MaxUses {
		return store.ErrAlreadyUsed
	}
	return nil
}

// OpenMagicLink lets somebody in with a link, for as long as the link lasts.
func (s *Service) OpenMagicLink(ctx context.Context, w http.ResponseWriter, serviceID uint, token string, visitor Visitor) error {
	link, err := s.sharedLink(ctx, serviceID, token, visitor.RemoteAddr)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	expiresAt := now.Add(hostSessionTTL)
	if link.ExpiresAt != nil && link.ExpiresAt.Before(expiresAt) {
		expiresAt = *link.ExpiresAt
	}
	grant := RouteGrant{ServiceID: serviceID, Method: domain.LoginTokenScopeMagicLink}
	visit, err := newVisit(grant, visitor, now, expiresAt)
	if err != nil {
		return err
	}
	visit.Method, visit.LinkID = domain.VisitMethodLink, &link.ID
	if err := s.visits.UseLink(ctx, link.ID, visit, now); err != nil {
		return err
	}
	grant.VisitID = visit.ID
	return s.setRouteAccessCookie(w, grant, expiresAt)
}

// CameWithLink tells whether a visitor is already in with the link, who may
// open it again although it is used up.
func (s *Service) CameWithLink(ctx context.Context, claims *RouteAccessClaims, token string) bool {
	if claims.VisitID == "" || s.visits == nil {
		return false
	}
	now := time.Now().UTC()
	visit, err := s.visits.Get(ctx, claims.ServiceID, claims.VisitID, now)
	if err != nil || visit.LinkID == nil {
		return false
	}
	link, err := s.visits.LinkByToken(ctx, claims.ServiceID, token, now)
	return err == nil && link.ID == *visit.LinkID
}

func (s *Service) sharedLink(ctx context.Context, serviceID uint, token, remoteAddr string) (*domain.SharedLink, error) {
	if serviceID == 0 || token == "" || s.visits == nil {
		return nil, ErrInvalidToken
	}
	// Only wrong links count, all guests of a party have the same address.
	limits := []attemptLimit{{key: "magic-consume:" + rateLimitNetwork(remoteAddr), limit: s.rateLimit.LoginAttempts}}
	if !s.countAttempt(ctx, limits) {
		return nil, ErrRateLimited
	}
	link, err := s.visits.LinkByToken(ctx, serviceID, token, time.Now().UTC())
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	s.forgetAttempt(ctx, limits)
	return link, nil
}
