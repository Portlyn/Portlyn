package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"portlyn/internal/domain"
)

func TestPasswordLimits(t *testing.T) {
	ctx := context.Background()
	const email, password = "lena@example.com", "StrongPass123!"
	start := func(t *testing.T) *Service {
		service, users := newStoreBackedService(t)
		service.rateLimit.LoginAttempts = 3
		hash, err := HashPassword(password)
		if err != nil {
			t.Fatal(err)
		}
		if err := users.Create(ctx, &domain.User{Email: email, PasswordHash: hash, Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}); err != nil {
			t.Fatal(err)
		}
		return service
	}
	login := func(service *Service, password, from string) error {
		_, err := service.Login(ctx, email, password, RequestMetadata{RemoteAddr: from})
		return err
	}

	t.Run("a stranger only locks out the own address", func(t *testing.T) {
		service := start(t)
		for range 40 {
			_ = service.countAttempt(ctx, service.passwordLimits(email, "198.51.100.1"))
		}
		if err := login(service, password, "198.51.100.1"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("no limit for the stranger: %v", err)
		}
		if err := login(service, password, "203.0.113.5"); err != nil {
			t.Fatalf("the owner is locked out: %v", err)
		}
	})

	t.Run("one IPv6 connection counts as one address", func(t *testing.T) {
		service := start(t)
		for i := range 3 {
			_ = service.countAttempt(ctx, service.passwordLimits(email, fmt.Sprintf("2001:db8:1:2::%d", i+1)))
		}
		if err := login(service, password, "[2001:db8:1:2:ffff::9]:443"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("got %v", err)
		}
		if err := login(service, password, "2001:db8:1:3::1"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("guessing from many addresses ends as well", func(t *testing.T) {
		service := start(t)
		for i := range 3 * broadLimitFactor {
			if !service.countAttempt(ctx, service.passwordLimits(email, fmt.Sprintf("198.51.100.%d", i+1))) {
				t.Fatalf("limited after %d addresses", i)
			}
		}
		if err := login(service, password, "203.0.113.5"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("got %v", err)
		}
	})

	t.Run("successful sign-ins do not count", func(t *testing.T) {
		service := start(t)
		for i := range 5 {
			if err := login(service, password, "203.0.113.5"); err != nil {
				t.Fatalf("sign-in %d: %v", i+1, err)
			}
		}
		for i := range 3 {
			if err := login(service, "wrong-password", "203.0.113.5"); !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("attempt %d: %v", i+1, err)
			}
		}
		if err := login(service, password, "203.0.113.5"); !errors.Is(err, ErrRateLimited) {
			t.Fatalf("failures no longer count: %v", err)
		}
	})
}
