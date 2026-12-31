package http

import (
	"net"
	stdhttp "net/http"
	"net/netip"
	"portlyn/internal/forwarded"
	"strings"
)

func (s *Server) requestSecure(r *stdhttp.Request) bool {
	if r.TLS != nil {
		return true
	}
	if !s.requestFromTrustedProxy(r) {
		return false
	}
	return strings.EqualFold(forwarded.First(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (s *Server) requestFromTrustedProxy(r *stdhttp.Request) bool {
	if r == nil || len(s.cfg.TrustedProxyCIDRs) == 0 {
		return false
	}
	addr, ok := forwarded.Peer(r)
	return ok && forwarded.Trusted(addr, s.cfg.TrustedProxyCIDRs)
}

func (s *Server) forwardedClientIP(r *stdhttp.Request) (netip.Addr, bool) {
	if !s.requestFromTrustedProxy(r) {
		return netip.Addr{}, false
	}
	return forwarded.ClientIP(r.Header, s.cfg.TrustedProxyCIDRs)
}

func (s *Server) clientIPForRequest(r *stdhttp.Request) string {
	if addr, ok := s.forwardedClientIP(r); ok {
		return addr.String()
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}
