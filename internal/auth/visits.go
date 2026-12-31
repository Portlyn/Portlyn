package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const (
	visitCleanInterval = time.Hour
	maxVisits          = 200
)

// Visitor is who sent a request, as far as the proxy can tell.
type Visitor struct {
	RequestMetadata
	Country string
}

func (s *Service) SetVisitStore(visits *store.VisitStore) {
	s.visits = visits
}

func newVisit(grant RouteGrant, visitor Visitor, now, expiresAt time.Time) (*domain.Visit, error) {
	id, err := randomSessionID()
	if err != nil {
		return nil, err
	}
	return &domain.Visit{
		ID:             id,
		ServiceID:      grant.ServiceID,
		Method:         grant.Method,
		Email:          grant.Email,
		PINFingerprint: grant.PINFingerprint,
		RemoteAddr:     visitor.RemoteAddr,
		UserAgent:      shortAgent(visitor.UserAgent),
		Country:        visitor.Country,
		FirstSeenAt:    now,
		LastSeenAt:     now,
		ExpiresAt:      expiresAt,
	}, nil
}

func shortAgent(value string) string {
	return strings.ToValidUTF8(value[:min(len(value), 512)], "")
}

// StartVisit lets somebody in who entered the PIN or a code.
func (s *Service) StartVisit(ctx context.Context, w http.ResponseWriter, grant RouteGrant, visitor Visitor) error {
	if s.visits == nil {
		return ErrInvalidToken
	}
	now := time.Now().UTC()
	expiresAt := now.Add(s.routeAuthTTL)
	grant.Email = strings.ToLower(strings.TrimSpace(grant.Email))
	visit, err := newVisit(grant, visitor, now, expiresAt)
	if err != nil {
		return err
	}
	if err := s.visits.Start(ctx, visit); err != nil {
		return err
	}
	grant.VisitID = visit.ID
	return s.setRouteAccessCookie(w, grant, expiresAt)
}

// VisitLasts tells whether the visit behind a route cookie goes on.
func (s *Service) VisitLasts(ctx context.Context, claims *RouteAccessClaims, visitor Visitor) bool {
	if claims.VisitID == "" {
		return true
	}
	if s.visits == nil {
		return false
	}
	now := time.Now().UTC()
	visit, err := s.visits.Get(ctx, claims.ServiceID, claims.VisitID, now)
	if err != nil {
		return false
	}
	if now.Sub(visit.LastSeenAt) >= store.VisitSeenInterval {
		if err := s.visits.Seen(ctx, visit.ID, visitor.RemoteAddr, visitor.Country, now); err != nil {
			slog.Warn("a visit could not be updated", "service_id", visit.ServiceID, "error", err)
		}
	}
	return true
}

// SeeAccount notes that somebody uses a service with an account and returns the
// ID of the visit. It is empty for requests that do not come with the cookie of
// a session, such as those of scripts.
func (s *Service) SeeAccount(ctx context.Context, sessionCookie, host string, serviceID uint, user *domain.User, visitor Visitor) (string, error) {
	claims, err := s.parseHostSessionToken(sessionCookie, host)
	if err != nil || claims.UserID != user.ID || claims.SessionID == 0 || s.visits == nil {
		return "", nil
	}
	return s.see(ctx, domain.Visit{Method: domain.VisitMethodAccount, SessionID: &claims.SessionID}, claims.SessionID, serviceID, user, visitor)
}

// VisitSource is what lets somebody in without a sign-in.
type VisitSource struct {
	Method string
	ID     uint
	Name   string
}

// SeeSource is SeeAccount for somebody who comes with a device, a key or a
// certificate. The user is nil when it belongs to nobody.
func (s *Service) SeeSource(ctx context.Context, source VisitSource, serviceID uint, user *domain.User, visitor Visitor) (string, error) {
	if s.visits == nil {
		return "", nil
	}
	return s.see(ctx, domain.Visit{Method: source.Method, SourceID: &source.ID, SourceName: source.Name}, source.ID, serviceID, user, visitor)
}

func (s *Service) see(ctx context.Context, visit domain.Visit, id, serviceID uint, user *domain.User, visitor Visitor) (string, error) {
	now := time.Now().UTC()
	visit.ID, visit.ServiceID = fmt.Sprintf("%s-%d-%d", visit.Method, id, serviceID), serviceID
	if user != nil {
		visit.UserID, visit.Email = &user.ID, user.Email
	}
	visit.RemoteAddr, visit.UserAgent, visit.Country = visitor.RemoteAddr, shortAgent(visitor.UserAgent), visitor.Country
	visit.FirstSeenAt, visit.LastSeenAt, visit.ExpiresAt = now, now, now.Add(s.refreshTokenTTL)
	return visit.ID, s.visits.StartOrSee(ctx, &visit)
}

func (s *Service) Visits(ctx context.Context, serviceID uint) ([]domain.Visit, error) {
	return s.visits.List(ctx, serviceID, maxVisits, time.Now().UTC())
}

// RemainingVisits returns those of the given visits that go on.
func (s *Service) RemainingVisits(ctx context.Context, ids []string) ([]string, error) {
	return s.visits.Remaining(ctx, ids, time.Now().UTC())
}

// ErrVisitHasSource is about a visit that would start again right away.
var ErrVisitHasSource = errors.New("block the device, or revoke the key or the certificate, to end this visit")

// EndVisit signs an account out in that browser, it would be let in again right
// away otherwise.
func (s *Service) EndVisit(ctx context.Context, serviceID uint, id string) (*domain.Visit, error) {
	now := time.Now().UTC()
	visit, err := s.visits.Get(ctx, serviceID, id, now)
	if err != nil {
		return nil, err
	}
	if visit.SourceID != nil {
		return nil, ErrVisitHasSource
	}
	if visit.SessionID != nil && visit.UserID != nil {
		if err := s.RevokeSession(ctx, *visit.UserID, *visit.SessionID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
	}
	return visit, s.visits.End(ctx, visit.ID, now)
}

// StartVisitCleanup removes links and visits that are over, now and then.
func (s *Service) StartVisitCleanup(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(visitCleanInterval)
		defer ticker.Stop()
		for {
			if err := s.visits.Clean(ctx, time.Now().UTC()); err != nil && ctx.Err() == nil {
				slog.Warn("old visits could not be removed", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
