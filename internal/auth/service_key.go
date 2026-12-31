package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/rate"
	"portlyn/internal/store"
)

const (
	serviceKeyScheme        = "plyk"
	serviceKeyTouchInterval = time.Minute
	// Browsers keep no cookie for longer. Whether the key is still valid is
	// checked with every request.
	serviceKeyCookieTTL = 400 * 24 * time.Hour
)

var serviceKeyPattern = regexp.MustCompile(`^(` + serviceKeyScheme + `_[0-9a-f]{8})_.+$`)

var ErrServiceKeyExpired = errors.New("service key expired")

type ServiceKeyStore interface {
	FindByPrefix(ctx context.Context, prefix string) (*domain.ServiceKey, error)
	TouchLastUsed(ctx context.Context, id uint, at time.Time) error
}

func (s *Service) SetServiceKeyStore(store ServiceKeyStore) {
	s.serviceKeys = store
}

func GenerateServiceKey() (prefix, key, hash string, err error) {
	return generateToken(serviceKeyScheme)
}

func LooksLikeServiceKey(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), serviceKeyScheme+"_")
}

// CheckServiceKey finds the key and tells wrong ones from expired ones. Only wrong
// attempts count against the limit, an app may send hundreds of right ones at once.
func (s *Service) CheckServiceKey(ctx context.Context, value string, serviceID uint, remoteAddr string) (*domain.ServiceKey, error) {
	if s.serviceKeys == nil {
		return nil, ErrInvalidToken
	}
	prefix := ""
	if parts := serviceKeyPattern.FindStringSubmatch(value); parts != nil {
		prefix = parts[1]
	}
	// An old phone with a revoked key must not lock out the others at home, so
	// the narrow limit is used up first.
	address := rate.ClientNetwork(rateLimitRemoteAddr(remoteAddr))
	limits := []attemptLimit{
		{key: "service-key:" + address + "|" + prefix, limit: s.rateLimit.LoginAttempts},
		{key: "service-key-ip:" + address, limit: s.rateLimit.LoginAttempts * broadLimitFactor},
	}
	now := time.Now().UTC()
	for _, item := range limits {
		if s.wrongServiceKeys.locked(item.key, now) {
			return nil, ErrRateLimited
		}
	}
	item, err := s.findServiceKey(ctx, prefix, value, serviceID, now)
	if err == nil {
		// An app loads many pictures at once, only one of these requests waits for the write.
		due := item.LastUsedAt == nil || now.Sub(*item.LastUsedAt) >= serviceKeyTouchInterval
		if due && s.touchedServiceKeys.lock(prefix, now, serviceKeyTouchInterval) {
			_ = s.serviceKeys.TouchLastUsed(ctx, item.ID, now)
		}
		return item, nil
	}
	if !errors.Is(err, ErrInvalidToken) && !errors.Is(err, ErrServiceKeyExpired) {
		return nil, err
	}
	for _, item := range limits {
		if s.exceedsLimit(ctx, item.key, item.limit) {
			s.wrongServiceKeys.lock(item.key, now, s.rateLimit.Window)
			return nil, ErrRateLimited
		}
	}
	return nil, err
}

// ServiceKeyOf looks a key up without counting the attempt, for a request that
// was let in with it before.
func (s *Service) ServiceKeyOf(ctx context.Context, value string, serviceID uint) (*domain.ServiceKey, error) {
	parts := serviceKeyPattern.FindStringSubmatch(value)
	if parts == nil || s.serviceKeys == nil {
		return nil, ErrInvalidToken
	}
	return s.findServiceKey(ctx, parts[1], value, serviceID, time.Now().UTC())
}

func (s *Service) findServiceKey(ctx context.Context, prefix, value string, serviceID uint, now time.Time) (*domain.ServiceKey, error) {
	if prefix == "" {
		return nil, ErrInvalidToken
	}
	item, err := s.serviceKeys.FindByPrefix(ctx, prefix)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(HashAPIToken(value)), []byte(item.KeyHash)) != 1 || item.ServiceID != serviceID {
		return nil, ErrInvalidToken
	}
	if item.Expired(now) {
		return nil, ErrServiceKeyExpired
	}
	return item, nil
}

// lockouts remembers who has used up the attempts, so that right keys do not
// have to be counted.
type lockouts struct {
	mu    sync.Mutex
	until map[string]time.Time
}

func (l *lockouts) locked(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return now.Before(l.until[key])
}

// lock is false when the key was locked already.
func (l *lockouts) lock(key string, now time.Time, window time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.until == nil {
		l.until = make(map[string]time.Time)
	}
	for old, until := range l.until {
		if !now.Before(until) {
			delete(l.until, old)
		}
	}
	if _, locked := l.until[key]; locked {
		return false
	}
	l.until[key] = now.Add(window)
	return true
}

const ServiceKeyCookiePrefix = "portlyn_service_key_"

func serviceKeyCookieName(serviceID uint) string {
	return fmt.Sprintf("%s%d", ServiceKeyCookiePrefix, serviceID)
}

func ServiceKeyFromCookie(r *http.Request, serviceID uint) string {
	cookie, err := r.Cookie(serviceKeyCookieName(serviceID))
	if err != nil {
		return ""
	}
	return cookie.Value
}

func SetServiceKeyCookie(w http.ResponseWriter, item *domain.ServiceKey, value string, secure bool) {
	ttl := serviceKeyCookieTTL
	if item.ExpiresAt != nil {
		ttl = min(ttl, time.Until(*item.ExpiresAt))
	}
	http.SetCookie(w, &http.Cookie{
		Name:     serviceKeyCookieName(item.ServiceID),
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   max(1, int(ttl.Seconds())),
	})
}
