package http

import (
	stdhttp "net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"portlyn/internal/accesslog"
	"portlyn/internal/audit"
	"portlyn/internal/domain"
)

// logRefusedSignIn records somebody who signed in for a service that does not
// let them in. The proxy only saw a visitor without a session.
func (s *Server) logRefusedSignIn(r *stdhttp.Request, user *domain.User, service domain.Service, host string) {
	const reason = "restricted_policy"
	_ = s.audit.LogHTTPAccess(r.Context(), audit.HTTPAccessEvent{
		Request: r, UserID: &user.ID, Action: "proxy_access", ResourceType: "service", ResourceID: &service.ID,
		StatusCode: stdhttp.StatusForbidden, Method: stdhttp.MethodGet, Host: host, Path: service.Path,
		Details: map[string]any{"outcome": "denied", "reason": reason, "service_name": service.Name, "email": user.Email},
	})
	address := s.clientIPForRequest(r)
	s.accessLog.Record(accesslog.Entry{
		Time: time.Now().UTC(), RequestID: middleware.GetReqID(r.Context()), Method: stdhttp.MethodGet, Host: host, Path: service.Path,
		Status: stdhttp.StatusForbidden, RemoteAddr: address, PeerAddr: address, UserAgent: r.UserAgent(),
		Outcome: "denied", Reason: reason, ServiceID: service.ID, ServiceName: service.Name, UserID: &user.ID, UserEmail: user.Email,
	})
}
