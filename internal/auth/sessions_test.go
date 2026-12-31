package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func signedInUser(t *testing.T, service *Service, users *store.UserStore) *LoginResult {
	t.Helper()
	ctx := context.Background()
	user := &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
	if err := users.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	login, err := service.CompletePasskeyLogin(ctx, user.ID, RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	return login
}

func TestParallelRenewalsGetTheSameSession(t *testing.T) {
	service, users := newStoreBackedService(t)
	ctx := context.Background()
	login := signedInUser(t, service, users)

	results := make([]*LoginResult, 8)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := service.RefreshSession(ctx, login.RefreshToken, RequestMetadata{})
			if err != nil {
				t.Errorf("renewal %d: %v", i, err)
				return
			}
			results[i] = result
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}
	for i, result := range results {
		if result.RefreshToken != results[0].RefreshToken || result.RefreshToken == login.RefreshToken {
			t.Fatalf("renewal %d got its own refresh token", i)
		}
		if _, _, _, err := service.AuthenticateAccessToken(ctx, result.Token); err != nil {
			t.Fatalf("renewal %d got a dead access token: %v", i, err)
		}
	}
	if _, err := service.RefreshSession(ctx, results[0].RefreshToken, RequestMetadata{}); err != nil {
		t.Fatalf("the next renewal fails: %v", err)
	}
}

func TestReplacedRefreshTokenEndsAfterAMinute(t *testing.T) {
	service, users := newStoreBackedService(t)
	ctx := context.Background()
	login := signedInUser(t, service, users)
	renewed, err := service.RefreshSession(ctx, login.RefreshToken, RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.replacedSession(ctx, login.RefreshToken, time.Now().UTC().Add(refreshGrace+time.Second)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("an old token works for ever: %v", err)
	}
	if _, err := service.RefreshSession(ctx, renewed.RefreshToken, RequestMetadata{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RefreshSession(ctx, login.RefreshToken, RequestMetadata{}); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("a token from two renewals ago works: %v", err)
	}
}

func TestEndedSessionsCannotBeRenewed(t *testing.T) {
	ctx := context.Background()
	for name, end := range map[string]func(*Service, *store.UserStore, *LoginResult) error{
		"revoked": func(service *Service, _ *store.UserStore, login *LoginResult) error {
			return service.RevokeSession(ctx, login.User.ID, login.Session.ID)
		},
		"signed out": func(service *Service, _ *store.UserStore, login *LoginResult) error {
			return service.Logout(ctx, "", login.RefreshToken)
		},
		"turned off": func(_ *Service, users *store.UserStore, login *LoginResult) error {
			return users.UpdateColumns(ctx, login.User.ID, map[string]any{"active": false})
		},
	} {
		t.Run(name, func(t *testing.T) {
			service, users := newStoreBackedService(t)
			login := signedInUser(t, service, users)
			renewed, err := service.RefreshSession(ctx, login.RefreshToken, RequestMetadata{})
			if err != nil {
				t.Fatal(err)
			}
			login.RefreshToken = renewed.RefreshToken
			if err := end(service, users, login); err != nil {
				t.Fatal(err)
			}
			for _, token := range []string{login.RefreshToken, renewed.RefreshToken} {
				if _, err := service.RefreshSession(ctx, token, RequestMetadata{}); err == nil {
					t.Fatal("the session came back")
				}
			}
		})
	}
}

func TestSigningOutWithTheReplacedTokenEndsTheSession(t *testing.T) {
	service, users := newStoreBackedService(t)
	ctx := context.Background()
	login := signedInUser(t, service, users)
	renewed, err := service.RefreshSession(ctx, login.RefreshToken, RequestMetadata{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Logout(ctx, login.Token, login.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RefreshSession(ctx, renewed.RefreshToken, RequestMetadata{}); !errors.Is(err, ErrSessionRevoked) {
		t.Fatalf("still signed in: %v", err)
	}
}

func TestHostTokenOfAnEarlierDatabaseIsRefused(t *testing.T) {
	service, users := newStoreBackedService(t)
	ctx := context.Background()
	login := signedInUser(t, service, users)
	token, err := service.IssueHostSessionToken(&SessionBridgeClaims{UserID: login.User.ID, SessionID: login.Session.ID, Host: "wiki.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := service.AuthenticateHostSessionToken(ctx, token, "wiki.example.com"); err != nil {
		t.Fatal(err)
	}
	claims, err := service.parseHostSessionToken(token, "wiki.example.com")
	if err != nil {
		t.Fatal(err)
	}
	claims.IssuedAt.Time = login.Session.CreatedAt.Add(-time.Hour)
	if _, err := service.hostSessionFor(ctx, claims); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("a token older than the session opens it: %v", err)
	}
}

type sharedCache struct {
	AuthCache
	entries map[string]CachedAuthEntry
}

func (c *sharedCache) Get(_ context.Context, key string) (*CachedAuthEntry, bool, error) {
	entry, ok := c.entries[key]
	return &entry, ok, nil
}

func (c *sharedCache) Set(_ context.Context, key string, entry CachedAuthEntry, _ time.Duration) error {
	c.entries[key] = entry
	return nil
}

func TestAnotherHubCanTakeAccessAway(t *testing.T) {
	service, users := newStoreBackedService(t)
	cache := &sharedCache{entries: map[string]CachedAuthEntry{}}
	service.SetAuthCache(cache)
	ctx := context.Background()
	login := signedInUser(t, service, users)
	if _, _, _, err := service.AuthenticateAccessToken(ctx, login.Token); err != nil {
		t.Fatal(err)
	}
	if err := users.UpdateColumns(ctx, login.User.ID, map[string]any{"active": false}); err != nil {
		t.Fatal(err)
	}
	clear(cache.entries)
	if _, _, _, err := service.AuthenticateAccessToken(ctx, login.Token); !errors.Is(err, ErrInactiveUser) {
		t.Fatalf("the local copy outlives the shared one: %v", err)
	}
}
