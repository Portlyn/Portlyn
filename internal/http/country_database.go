package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
)

const (
	countryDatabaseUploadPath = "/api/v1/settings/network/country-database/upload"

	countryDatabaseUploadTimeout = 10 * time.Minute
)

type countryDatabaseResponse struct {
	geoip.Status
	// UsedBy counts services and ports that nobody can open without the files.
	UsedBy int `json:"used_by"`
}

func (s *Server) countryDatabaseStatus() geoip.Status {
	if s.countryDatabase == nil {
		return geoip.Status{State: geoip.StateOff}
	}
	return s.countryDatabase.Status()
}

func (s *Server) countryDatabasePayload() (countryDatabaseResponse, error) {
	users, err := s.placeRuleUsers(s.crowdsecContext())
	return countryDatabaseResponse{Status: s.countryDatabaseStatus(), UsedBy: len(users)}, err
}

type placeRuleUser struct {
	name  string
	rules placeRules
}

// placeRuleUsers returns the active services and ports with rules for
// countries or operators.
func (s *Server) placeRuleUsers(ctx context.Context) ([]placeRuleUser, error) {
	services, err := s.services.List(ctx)
	if err != nil {
		return nil, err
	}
	ports, err := s.portForwards.List(ctx)
	if err != nil {
		return nil, err
	}
	var users []placeRuleUser
	for _, item := range services {
		if rules := placeRulesOf(item); item.Enabled && rules.any() {
			users = append(users, placeRuleUser{item.Name, rules})
		}
	}
	for _, item := range ports {
		if rules := portPlaceRules(item); item.Enabled && rules.any() {
			users = append(users, placeRuleUser{item.Name, rules})
		}
	}
	return users, nil
}

// countryDatabaseWarnings names what nobody can open because a file is
// missing, and data that gets old.
func (s *Server) countryDatabaseWarnings(ctx context.Context) ([]map[string]any, error) {
	users, err := s.placeRuleUsers(ctx)
	if err != nil {
		return nil, err
	}
	var warnings []map[string]any
	var closed []string
	for _, user := range users {
		if len(user.rules.countries) > 0 && !s.geoip.Available() || len(user.rules.asns) > 0 && !s.geoip.HasOperators() {
			closed = append(closed, user.name)
		}
	}
	if len(closed) > 0 && !s.cfg.GeoIPFailOpen {
		warnings = append(warnings, map[string]any{
			"code":    "country_database_missing",
			"message": "The country database is not loaded, visitors are refused.",
			"names":   closed,
		})
	}
	if status := s.countryDatabaseStatus(); status.State == geoip.StateOutdated {
		warnings = append(warnings, map[string]any{
			"code":     "country_database_outdated",
			"message":  "The country database is older than 45 days.",
			"built_at": status.BuiltAt,
		})
	}
	return warnings, nil
}

func (s *Server) refreshCountryDatabase(ctx context.Context) {
	if s.countryDatabase == nil {
		return
	}
	if err := s.countryDatabase.Refresh(context.WithoutCancel(ctx)); err != nil {
		s.logger.Warn("country database: applying the settings failed", "error", err)
	}
}

func (s *Server) handleUpdateCountryDatabase(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.countryDatabase == nil || !s.countryDatabase.Status().Automatic {
		writeErrorRequest(w, r, stdhttp.StatusConflict, "country_database_not_automatic", "automatic updates are off")
		return
	}
	s.countryDatabase.UpdateNow()
	s.writeCountryDatabase(w, stdhttp.StatusAccepted)
}

func (s *Server) handleUploadCountryDatabase(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	// Several megabytes over a slow line take longer than any other request.
	control := stdhttp.NewResponseController(w)
	_ = control.SetReadDeadline(time.Now().Add(countryDatabaseUploadTimeout))
	_ = control.SetWriteDeadline(time.Now().Add(countryDatabaseUploadTimeout))
	upload, err := geoip.ReadUpload(r.Body)
	if err != nil {
		var tooLarge *stdhttp.MaxBytesError
		if errors.As(err, &tooLarge) {
			err = errors.New("the file is larger than 64 MB")
		}
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "invalid_country_database", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), time.Minute)
	defer cancel()
	if err := s.countryUploads.Save(ctx, string(upload.Kind), upload.SHA256, upload.Packed); err != nil {
		s.internalError(w, err)
		return
	}
	if err := s.changeCountrySettings(ctx, func(settings *domain.AppSettings) {
		settings.CountryDatabaseEnabled = true
		if upload.Kind == geoip.Country {
			settings.GeoIPDBPath = ""
		}
	}); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(ctx, r, s.currentUserID(r), "country_database_uploaded", "network_settings", nil, map[string]any{
		"kind":   string(upload.Kind),
		"sha256": upload.SHA256,
	})
	s.writeCountryDatabase(w, stdhttp.StatusOK)
}

// handleForgetCountryDatabaseUpload goes back to automatic updates.
func (s *Server) handleForgetCountryDatabaseUpload(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if err := s.countryUploads.Clear(r.Context()); err != nil {
		s.internalError(w, err)
		return
	}
	if err := s.changeCountrySettings(r.Context(), func(settings *domain.AppSettings) { settings.GeoIPDBPath = "" }); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "country_database_automatic", "network_settings", nil, nil)
	s.writeCountryDatabase(w, stdhttp.StatusOK)
}

func (s *Server) changeCountrySettings(ctx context.Context, change func(*domain.AppSettings)) error {
	settings, err := s.appSettings.Get(ctx)
	if err != nil {
		return err
	}
	change(settings)
	if err := s.appSettings.Upsert(ctx, settings); err != nil {
		return err
	}
	s.refreshCountryDatabase(ctx)
	return nil
}

func (s *Server) writeCountryDatabase(w stdhttp.ResponseWriter, status int) {
	payload, err := s.countryDatabasePayload()
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, status, payload)
}
