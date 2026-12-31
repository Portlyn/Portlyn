package firststart

import (
	"context"
	"encoding/json"
	"net/http"
	"net/mail"
	"strings"

	"portlyn/internal/audit"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type startRequest struct {
	Address  string `json:"address"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// handleStart makes the first account. The settings come first, so that a hub
// that stops in between asks for everything again.
func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	var request startRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "the request is not valid")
		return
	}
	email := strings.ToLower(strings.TrimSpace(request.Email))
	if parsed, err := mail.ParseAddress(email); err != nil || parsed.Address != email || len(email) > 255 {
		writeError(w, http.StatusBadRequest, "invalid_email", "enter a valid email address")
		return
	}
	if len(request.Password) < 8 || len(request.Password) > 72 {
		writeError(w, http.StatusBadRequest, "invalid_password", "the password needs 8 to 72 characters")
		return
	}

	if !s.begin(w, r) {
		return
	}
	defer s.mu.Unlock()
	address := s.cfg.FrontendBaseURL
	if s.cfg.FrontendBaseURLDefault {
		var err error
		if address, err = dashboardAddress(request.Address, r); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_address", err.Error())
			return
		}
	}
	ctx := context.WithoutCancel(r.Context())
	if err := s.saveAddress(ctx, address, temporaryHost(address, r)); err != nil {
		s.internalError(w, err)
		return
	}
	hash, err := auth.HashPassword(request.Password)
	if err != nil {
		s.internalError(w, err)
		return
	}
	user := &domain.User{Email: email, PasswordHash: hash, Role: domain.RoleAdmin, Active: true, AuthProvider: domain.AuthProviderLocal}
	if err := store.NewUserStore(s.db).Create(ctx, user); err != nil {
		s.internalError(w, err)
		return
	}
	s.record(r, "setup_completed", &user.ID, map[string]any{"email": email, "address": address})
	writeJSON(w, http.StatusCreated, map[string]string{"email": email, "address": address})
	s.finish()
}

// begin holds the lock when it returns true.
func (s *Server) begin(w http.ResponseWriter, r *http.Request) bool {
	if !s.mu.TryLock() {
		writeError(w, http.StatusConflict, "setup_running", "the setup is already running")
		return false
	}
	if !s.finished {
		// Another hub on the same database may have been faster.
		empty, err := withoutAccount(r.Context(), s.db)
		if err != nil {
			s.mu.Unlock()
			s.internalError(w, err)
			return false
		}
		if !empty {
			s.finish()
		}
	}
	if s.finished {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "setup_done", "this hub is already set up")
		return false
	}
	return true
}

func (s *Server) saveAddress(ctx context.Context, address, temporary string) error {
	settings := store.NewAppSettingsStore(s.db)
	if err := settings.SeedDefaults(ctx, s.cfg); err != nil {
		return err
	}
	item, err := settings.Get(ctx)
	if err != nil {
		return err
	}
	item.FrontendBaseURL = address
	item.DashboardTemporaryHost = temporary
	item.RedirectHTTPToHTTPS = strings.HasPrefix(address, "https://")
	return settings.Upsert(ctx, item)
}

func (s *Server) record(r *http.Request, action string, userID *uint, details map[string]any) {
	log := audit.NewDirectLogger(store.NewAuditStore(s.db, []byte(s.cfg.AuditHMACSecret)))
	if err := log.LogRequest(context.WithoutCancel(r.Context()), r, userID, action, "system", nil, details); err != nil {
		s.logger.Error("the setup could not be written to the audit log", "error", err)
	}
}
