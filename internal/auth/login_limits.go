package auth

import (
	"context"

	"portlyn/internal/rate"
)

// broadLimitFactor applies where many people share a counter. A stranger who
// fails from one address only uses up the limit of that address.
const broadLimitFactor = 10

type attemptLimit struct {
	key   string
	limit int
}

// passwordLimits puts the narrow limit first: once it is reached, further
// attempts from there no longer count against the account.
func (s *Service) passwordLimits(email, remoteAddr string) []attemptLimit {
	address := rate.ClientNetwork(rateLimitRemoteAddr(remoteAddr))
	return []attemptLimit{
		{key: "pwd:" + address + "|" + email, limit: s.rateLimit.LoginAttempts},
		{key: "pwd-ip:" + address, limit: s.rateLimit.LoginAttempts * broadLimitFactor},
		{key: "pwd-user:" + email, limit: s.rateLimit.LoginAttempts * broadLimitFactor},
	}
}

func (s *Service) countAttempt(ctx context.Context, limits []attemptLimit) bool {
	for _, item := range limits {
		if s.exceedsLimit(ctx, item.key, item.limit) {
			return false
		}
	}
	return true
}

func (s *Service) forgetAttempt(ctx context.Context, limits []attemptLimit) {
	for _, item := range limits {
		if s.distributedRateLimiter == nil || s.distributedRateLimiter.Refund(ctx, item.key) != nil {
			_ = s.fallbackRateLimiter.Refund(ctx, item.key)
		}
	}
}
