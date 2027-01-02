package http

import (
	"errors"
	stdhttp "net/http"

	"portlyn/internal/auth"
)

type rescueRequest struct {
	Token    string `json:"token" validate:"required,max=128"`
	Password string `json:"password" validate:"required,min=8,max=72"`
}

// handleRescue takes the link that "portlyn rescue" printed on the server.
func (s *Server) handleRescue(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req rescueRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if len(req.Password) > 72 {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "validation_error", "the password is too long")
		return
	}
	result, err := s.auth.Rescue(r.Context(), req.Token, req.Password, s.requestMeta(r))
	if err != nil {
		_ = s.audit.LogRequest(r.Context(), r, nil, "rescue_failed", "auth", nil, nil)
		switch {
		case errors.Is(err, auth.ErrRateLimited):
			writeErrorRequest(w, r, stdhttp.StatusTooManyRequests, "rate_limited", "too many attempts")
		case errors.Is(err, auth.ErrInvalidToken):
			writeErrorRequest(w, r, stdhttp.StatusUnauthorized, "invalid_rescue_link", "the link is not valid anymore")
		default:
			s.internalError(w, err)
		}
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, &result.User.ID, "rescue_succeeded", "auth", nil, map[string]any{"email": result.User.Email})
	s.writeLoginResult(w, r, result)
}
