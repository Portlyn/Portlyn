package http

import (
	"cmp"
	"context"
	stdhttp "net/http"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type requestLogSettings struct {
	Enabled        bool   `json:"enabled"`
	Days           int    `json:"days"`
	Addresses      string `json:"addresses"`
	TrafficLimitGB int    `json:"traffic_limit_gb"`
	// StoredBytes and StoredSince describe the files of this hub.
	StoredBytes int64      `json:"stored_bytes"`
	StoredSince *time.Time `json:"stored_since,omitempty"`
}

type updateRequestLogSettingsRequest struct {
	Enabled        *bool   `json:"enabled"`
	Days           *int    `json:"days" validate:"omitempty,min=1,max=365"`
	Addresses      *string `json:"addresses" validate:"omitempty,oneof=full short none"`
	TrafficLimitGB *int    `json:"traffic_limit_gb" validate:"omitempty,min=0,max=10000000"`
}

func requestLogRules(item *domain.AppSettings) accesslog.Settings {
	return accesslog.Settings{
		Off:       item.RequestLogDisabled,
		Days:      cmp.Or(item.RequestLogDays, accesslog.DefaultDays),
		Addresses: cmp.Or(item.RequestLogAddresses, accesslog.AddressesFull),
	}
}

// RequestLogRules tells the request log what it may keep.
func RequestLogRules(settings *store.AppSettingsStore) func(context.Context) (accesslog.Settings, error) {
	return func(ctx context.Context) (accesslog.Settings, error) {
		item, err := settings.Get(ctx)
		if err != nil {
			return accesslog.Settings{}, err
		}
		return requestLogRules(item), nil
	}
}

func (s *Server) requestLogSettingsResponse(item *domain.AppSettings) requestLogSettings {
	rules := requestLogRules(item)
	out := requestLogSettings{Enabled: !rules.Off, Days: rules.Days, Addresses: rules.Addresses, TrafficLimitGB: item.TrafficLimitGB}
	bytes, since := s.accessLog.Usage()
	if out.StoredBytes = bytes; !since.IsZero() {
		out.StoredSince = &since
	}
	return out
}

func (s *Server) handleGetRequestLogSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, s.requestLogSettingsResponse(item))
}

func (s *Server) handleUpdateRequestLogSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req updateRequestLogSettingsRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if req.Enabled != nil {
		item.RequestLogDisabled = !*req.Enabled
	}
	if req.Days != nil {
		item.RequestLogDays = *req.Days
	}
	if req.Addresses != nil {
		item.RequestLogAddresses = *req.Addresses
	}
	if req.TrafficLimitGB != nil {
		item.TrafficLimitGB = *req.TrafficLimitGB
	}
	if err := s.appSettings.Upsert(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	if err := s.accessLog.Reload(r.Context()); err != nil {
		s.logger.Warn("request log: reading the settings failed", "error", err)
	}
	if err := s.accessLog.Tidy(); err != nil {
		s.logger.Warn("request log: tidying up failed", "error", err)
	}
	rules := requestLogRules(item)
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "request_log", nil, map[string]any{
		"enabled": !rules.Off, "days": rules.Days, "addresses": rules.Addresses, "traffic_limit_gb": item.TrafficLimitGB,
	})
	writeJSON(w, stdhttp.StatusOK, s.requestLogSettingsResponse(item))
}
