package http

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/rate"
)

func (s *Server) nodeTransportSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !s.cfg.NodeTrustForwardedProto || !s.requestFromTrustedProxy(r) {
		return false
	}
	return strings.EqualFold(forwardedProtoHeader(r), "https")
}

func (s *Server) nodeTransportAllowed(r *http.Request) bool {
	return !s.cfg.NodeRequireHTTPS || s.cfg.AllowInsecureDevMode || s.nodeTransportSecure(r)
}

func (s *Server) requireNodeSecureTransport(w http.ResponseWriter, r *http.Request) bool {
	if s.nodeTransportAllowed(r) {
		return true
	}
	writeErrorRequest(w, r, http.StatusUpgradeRequired, "insecure_transport", "node endpoints require https transport")
	return false
}

func (s *Server) enforceNodeRateLimit(w http.ResponseWriter, r *http.Request, bucket string, limit int, window time.Duration) bool {
	if s.nodeRateLimiter == nil || limit <= 0 || window <= 0 {
		return true
	}
	return s.withinRate(w, r, bucket, bucket+":"+rate.ClientNetwork(s.clientIPForRequest(r)), limit, window)
}

func (s *Server) withinRate(w http.ResponseWriter, r *http.Request, bucket, key string, limit int, window time.Duration) bool {
	allowed, _, reset, err := s.nodeRateLimiter.Allow(r.Context(), key, limit, window)
	if err != nil {
		s.logger.Error("node rate limit check failed", "bucket", bucket, "error", err)
		return true
	}
	if allowed {
		return true
	}
	retryAfter := int(time.Until(reset).Seconds())
	if retryAfter < 1 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	writeErrorRequest(w, r, http.StatusTooManyRequests, "rate_limited", "too many requests")
	return false
}

func forwardedProtoHeader(r *http.Request) string {
	value := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	if value == "" {
		return ""
	}
	parts := strings.Split(value, ",")
	return strings.ToLower(strings.TrimSpace(parts[0]))
}
