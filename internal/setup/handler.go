package setup

import (
	"encoding/json"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Handler answers every host in the same way.
func (s *Server) Handler() http.Handler {
	api := s.Routes()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/livez" || r.URL.Path == "/readyz" || r.URL.Path == "/healthz":
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		case strings.HasPrefix(r.URL.Path, "/api/"):
			api.ServeHTTP(w, r)
		case s.pages == nil:
			http.Error(w, "This build has no dashboard. Set ADMIN_EMAIL and ADMIN_PASSWORD.", http.StatusServiceUnavailable)
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			writeError(w, http.StatusForbidden, "setup_required", "this hub is not set up yet")
		case isSetupPage(r.URL.Path):
			s.pages.ServeHTTP(noReferrer{w}, r)
		default:
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, "/setup/", http.StatusFound)
		}
	})
}

// Routes is the API of the setup.
func (s *Server) Routes() chi.Router {
	r := chi.NewRouter()
	refuse := func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "setup_required", "this hub is not set up yet")
	}
	r.NotFound(refuse)
	r.MethodNotAllowed(refuse)
	r.Get("/api/v1/setup", s.withCode(s.handleStatus))
	r.Post("/api/v1/setup", s.withCode(s.handleStart))
	r.Post("/api/v1/setup/restore", s.withCode(s.handleRestore))
	return r
}

func isSetupPage(name string) bool {
	if name == "/setup" || strings.HasPrefix(name, "/setup/") || strings.HasPrefix(name, "/_next/") {
		return true
	}
	switch path.Ext(name) {
	case ".svg", ".png", ".ico", ".webmanifest":
		return path.Dir(name) == "/"
	}
	return false
}

// noReferrer keeps the code in the address of the page away from other sites.
type noReferrer struct{ http.ResponseWriter }

func (w noReferrer) WriteHeader(status int) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.ResponseWriter.WriteHeader(status)
}

func (w noReferrer) Write(content []byte) (int, error) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	return w.ResponseWriter.Write(content)
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fixed := ""
	if !s.cfg.FrontendBaseURLDefault {
		fixed = s.cfg.FrontendBaseURL
	}
	writeJSON(w, http.StatusOK, map[string]string{"fixed_address": fixed})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{
		"code": code, "message": message, "status": status, "timestamp": time.Now().UTC(),
	}})
}

func (s *Server) internalError(w http.ResponseWriter, err error) {
	s.logger.Error("setup failed", "error", err)
	writeError(w, http.StatusInternalServerError, "internal_error", "an internal error occurred")
}
