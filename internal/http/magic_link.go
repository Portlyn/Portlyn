package http

import (
	"errors"
	"io"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
)

type issueMagicLinkRequest struct {
	TTLSeconds *int    `json:"ttl_seconds" validate:"omitempty,gte=60,lte=2592000"`
	Label      *string `json:"label" validate:"omitempty,max=255"`
}

type issueMagicLinkResponse struct {
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

// handleIssueMagicLink is the older way to share a service, for one person. The
// body may be missing.
func (s *Server) handleIssueMagicLink(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.loadSharedService(w, r)
	if !ok {
		return
	}
	var req issueMagicLinkRequest
	if err := decodeStrictJSON(r, &req); err != nil && !errors.Is(err, io.EOF) {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "invalid_json", describeJSONError(err))
		return
	}
	if err := s.validate.Struct(req); err != nil {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "validation_error", formatValidationError(err))
		return
	}
	ttl := 2 * time.Hour
	if req.TTLSeconds != nil {
		ttl = time.Duration(*req.TTLSeconds) * time.Second
	}
	label := ""
	if req.Label != nil {
		label = *req.Label
	}
	result, err := s.auth.IssueMagicLink(r.Context(), service.ID, ttl, label)
	if err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "magic_link_issued", "service", &service.ID, map[string]any{
		"service_id": service.ID,
		"ttl":        ttl.String(),
		"label":      label,
	})
	writeJSON(w, stdhttp.StatusCreated, issueMagicLinkResponse{
		URL:       s.sharedLinkURL(service, result.Token),
		Token:     result.Token,
		ExpiresAt: result.ExpiresAt,
	})
}

func (s *Server) loadSharedService(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Service, bool) {
	service, ok := s.loadService(w, r)
	if !ok {
		return nil, false
	}
	if domain.IsWildcardHost(domain.ServiceHost(*service)) {
		writeError(w, stdhttp.StatusBadRequest, "wildcard_service", "links need a service with a fixed hostname")
		return nil, false
	}
	if service.IsTerminal() {
		writeError(w, stdhttp.StatusBadRequest, "sign_in_required", "SSH and VNC services always need a sign-in")
		return nil, false
	}
	if s.lockdown.Closes(service.StaysOpen) {
		writeError(w, stdhttp.StatusConflict, "lockdown", "shared links do not work during a lockdown")
		return nil, false
	}
	return service, true
}

func (s *Server) sharedLinkURL(service *domain.Service, token string) string {
	scheme := "https"
	if s.cfg.AllowInsecureDevMode {
		scheme = "http"
	}
	return scheme + "://" + strings.ToLower(domain.ServiceHost(*service)) + s.sharedPort(s.cfg.FrontendBaseURL) +
		"/_portlyn/magic/" + token + "?service=" + strconv.FormatUint(uint64(service.ID), 10)
}
