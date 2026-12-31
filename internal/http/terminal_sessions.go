package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/webterm"
)

func (s *Server) handleListTerminalSessions(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	serviceID := uint64(0)
	if raw := r.URL.Query().Get("service_id"); raw != "" {
		var err error
		if serviceID, err = strconv.ParseUint(raw, 10, strconv.IntSize); err != nil || serviceID == 0 {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", "service_id must be a number")
			return
		}
	}
	items, err := s.terminals.ListSessions(r.Context(), uint(serviceID))
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

func (s *Server) handleEndTerminalSession(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.terminals.RequestEnd(r.Context(), id); err != nil {
		s.handleStoreError(w, err)
		return
	}
	if gateway := s.proxy.Terminals(); gateway != nil {
		gateway.End(id)
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "end", "terminal_session", &id, map[string]any{"session_id": id})
	w.WriteHeader(stdhttp.StatusNoContent)
}

type hostKeyResponse struct {
	Confirmed bool                   `json:"confirmed"`
	HostKey   *domain.ServiceHostKey `json:"host_key"`
}

func (s *Server) handleGetHostKey(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.terminalService(w, r)
	if !ok {
		return
	}
	key, err := s.terminals.HostKey(r.Context(), service.ID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, err)
		return
	}
	if key != nil && key.Target != webterm.HostKeyTarget(*service) {
		key = nil
	}
	writeJSON(w, stdhttp.StatusOK, hostKeyResponse{Confirmed: key != nil, HostKey: key})
}

func (s *Server) handleForgetHostKey(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.terminalService(w, r)
	if !ok {
		return
	}
	if err := s.terminals.DeleteHostKey(r.Context(), service.ID); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "host_key_forgotten", "service", &service.ID, map[string]any{"service_name": service.Name})
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) terminalService(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Service, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	service, err := s.services.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return service, true
}

// terminalHealth leaves VNC alone. Common VNC servers lock out an address after
// a few connections without a sign-in.
func (s *Server) terminalHealth(ctx context.Context, item domain.Service, checkedAt time.Time) serviceHealthInfo {
	gateway := s.proxy.Terminals()
	if item.Kind() != domain.ServiceKindSSH || gateway == nil {
		return serviceHealthInfo{Status: "pending", Reason: "not_checked", CheckedAt: checkedAt}
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	started := time.Now()
	if err := gateway.Probe(ctx, item); err != nil {
		return serviceHealthInfo{Status: "unhealthy", Error: err.Error(), Reason: "target_probe_failed", CheckedAt: checkedAt}
	}
	return serviceHealthInfo{Status: "healthy", Reason: "target_reachable", CheckedAt: checkedAt, Latency: time.Since(started)}
}

// webTarget lets the host of an SSH or VNC target pass the checks for websites.
func webTarget(raw string) string {
	kind := domain.Service{TargetURL: raw}.Kind()
	if kind == domain.ServiceKindWeb {
		return raw
	}
	return "http" + strings.TrimSpace(raw)[len(kind):]
}
