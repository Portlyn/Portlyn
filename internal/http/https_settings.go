package http

import (
	"context"
	stdhttp "net/http"
	"net/netip"
	"strings"

	"portlyn/internal/dnscheck"
	"portlyn/internal/domain"
)

type httpsSettingsResponse struct {
	RedirectHTTPToHTTPS      bool         `json:"redirect_http_to_https"`
	RedirectHTTPToHTTPSFixed bool         `json:"redirect_http_to_https_fixed"`
	ACMEEmail                string       `json:"acme_email"`
	ACMEEmailFixed           bool         `json:"acme_email_fixed"`
	ACMEEnabled              bool         `json:"acme_enabled"`
	PublicAddresses          []string     `json:"public_addresses"`
	DetectedAddresses        []netip.Addr `json:"detected_addresses"`
}

func (s *Server) handleGetHTTPSSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	response := httpsSettingsResponse{PublicAddresses: settings.PublicAddresses, DetectedAddresses: []netip.Addr{}}
	if response.PublicAddresses == nil {
		response.PublicAddresses = []string{}
	}
	if s.acme != nil {
		values, err := s.acme.HTTPSSettings(r.Context())
		if err != nil {
			s.internalError(w, err)
			return
		}
		public, _ := s.names().Public(r.Context())
		response.RedirectHTTPToHTTPS, response.RedirectHTTPToHTTPSFixed = values.Redirect, values.RedirectFixed
		response.ACMEEmail, response.ACMEEmailFixed = values.Email, values.EmailFixed
		response.ACMEEnabled = s.acme.Active()
		response.DetectedAddresses = nonNil(public)
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) handleUpdateHTTPSSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req updateHTTPSSettingsRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	if req.RedirectHTTPToHTTPS != nil {
		if fixed := s.cfg.RedirectHTTPToHTTPS; fixed != nil && *fixed != *req.RedirectHTTPToHTTPS {
			writeError(w, stdhttp.StatusConflict, "fixed_by_environment", "REDIRECT_HTTP_TO_HTTPS is set on the server")
			return
		}
		settings.RedirectHTTPToHTTPS = *req.RedirectHTTPToHTTPS
	}
	emailChanged := false
	if req.ACMEEmail != nil {
		email := strings.TrimSpace(*req.ACMEEmail)
		if email != "" && s.validate.Var(email, "email") != nil {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", "This is not an email address")
			return
		}
		if fixed := strings.TrimSpace(s.cfg.ACMEEmail); fixed != "" && fixed != email {
			writeError(w, stdhttp.StatusConflict, "fixed_by_environment", "ACME_EMAIL is set on the server")
			return
		}
		emailChanged = settings.ACMEEmail != email
		settings.ACMEEmail = email
	}
	if req.PublicAddresses != nil {
		settings.PublicAddresses = domain.JSONStringSlice{}
		for _, value := range *req.PublicAddresses {
			address, err := netip.ParseAddr(strings.TrimSpace(value))
			if err != nil || !dnscheck.Public(address) {
				writeError(w, stdhttp.StatusBadRequest, "validation_error", value+" is not an address on the internet")
				return
			}
			if dnscheck.BehindCloudflare(address.Unmap()) {
				writeError(w, stdhttp.StatusBadRequest, "validation_error", value+" belongs to Cloudflare. Enter the address of your server")
				return
			}
			settings.PublicAddresses = append(settings.PublicAddresses, address.Unmap().String())
		}
	}
	if err := s.appSettings.Upsert(r.Context(), settings); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "https_settings", nil, map[string]any{
		"redirect_http_to_https": settings.RedirectHTTPToHTTPS,
		"public_addresses":       settings.PublicAddresses,
	})
	s.applyHTTPSSettings(r.Context(), req.PublicAddresses != nil, emailChanged)
	s.handleGetHTTPSSettings(w, r)
}

func (s *Server) applyHTTPSSettings(ctx context.Context, addressesChanged, emailChanged bool) {
	if s.acme == nil {
		return
	}
	s.acme.ReloadSettings()
	if addressesChanged {
		s.retryNames(ctx)
	}
	if emailChanged {
		s.acme.RetryFailed(ctx, func(item domain.Certificate) bool {
			return item.FailureCode == domain.CertificateFailureEmailRefused
		})
	}
}

func (s *Server) redirectsToHTTPS(ctx context.Context) bool {
	if s.acme == nil {
		return false
	}
	settings, err := s.acme.HTTPSSettings(ctx)
	return err == nil && settings.Redirect
}
