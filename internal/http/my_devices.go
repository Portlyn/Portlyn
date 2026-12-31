package http

import (
	stdhttp "net/http"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/tunnel"
)

type myDevicesResponse struct {
	// Limit is how many devices a person may add, 0 means none.
	Limit   int        `json:"limit"`
	Devices []myDevice `json:"devices"`
}

type myDevice struct {
	ID            uint       `json:"id"`
	Name          string     `json:"name"`
	Outdated      bool       `json:"outdated"`
	Enabled       bool       `json:"enabled"`
	LastHandshake *time.Time `json:"last_handshake"`
	CreatedAt     time.Time  `json:"created_at"`
}

type myDeviceRequest struct {
	Name string `json:"name" validate:"required,max=255"`
}

type myDeviceConfigResponse struct {
	Name       string `json:"name"`
	ConfigText string `json:"config_text"`
}

func (s *Server) handleListMyDevices(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing auth context")
		return
	}
	response := myDevicesResponse{Devices: []myDevice{}}
	if s.tunnel == nil {
		writeJSON(w, stdhttp.StatusOK, response)
		return
	}
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if settings.TunnelEnabled {
		response.Limit = settings.DevicesPerPerson
	}
	items, err := s.clients.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	own := make([]domain.Client, 0)
	for _, item := range items {
		if item.UserID != nil && *item.UserID == user.ID {
			own = append(own, item)
		}
	}
	if err := s.tunnel.MarkOutdated(r.Context(), own); err != nil {
		s.internalError(w, err)
		return
	}
	handshakes := s.tunnel.PeerHandshakes()
	for _, item := range own {
		device := myDevice{ID: item.ID, Name: item.Name, Outdated: item.Outdated, Enabled: item.Enabled, CreatedAt: item.CreatedAt}
		if at, ok := handshakes[item.WGPublicKey]; ok {
			device.LastHandshake = &at
		}
		response.Devices = append(response.Devices, device)
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) handleAddMyDevice(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing auth context")
		return
	}
	var req myDeviceRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if s.tunnel == nil || !settings.TunnelEnabled || settings.DevicesPerPerson == 0 {
		writeError(w, stdhttp.StatusForbidden, "devices_not_allowed", "adding devices is turned off")
		return
	}
	bundle, client, err := s.tunnel.AddOwnDevice(r.Context(), user.ID, req.Name)
	if err != nil {
		s.deviceError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, &user.ID, "create", "client", &client.ID, map[string]any{
		"name":      client.Name,
		"tunnel_ip": client.WGTunnelIP,
		"user_id":   user.ID,
	})
	writeJSON(w, stdhttp.StatusCreated, myDeviceConfigResponse{Name: client.Name, ConfigText: tunnel.RenderClientConfig(*bundle)})
}

func (s *Server) handleRenameMyDevice(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	device, ok := s.loadMyDevice(w, r)
	if !ok {
		return
	}
	var req myDeviceRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	client, err := s.tunnel.UpdateClient(r.Context(), device.ID, tunnel.DeviceChange{Name: &req.Name})
	if err != nil {
		s.deviceError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, device.UserID, "update", "client", &client.ID, map[string]any{"name": client.Name})
	writeJSON(w, stdhttp.StatusOK, myDevice{ID: client.ID, Name: client.Name, CreatedAt: client.CreatedAt})
}

func (s *Server) handleRotateMyDevice(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	device, ok := s.loadMyDevice(w, r)
	if !ok {
		return
	}
	bundle, client, err := s.tunnel.RotateClient(r.Context(), device.ID)
	if err != nil {
		s.deviceError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, device.UserID, "rotate", "client", &client.ID, nil)
	writeJSON(w, stdhttp.StatusOK, myDeviceConfigResponse{Name: client.Name, ConfigText: tunnel.RenderClientConfig(*bundle)})
}

func (s *Server) handleRemoveMyDevice(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	device, ok := s.loadMyDevice(w, r)
	if !ok {
		return
	}
	if err := s.tunnel.RevokeClient(r.Context(), device.ID); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, device.UserID, "delete", "client", &device.ID, map[string]any{"name": device.Name})
	w.WriteHeader(stdhttp.StatusNoContent)
}

// loadMyDevice answers for devices of others as if they did not exist.
func (s *Server) loadMyDevice(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Client, bool) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing auth context")
		return nil, false
	}
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	device, err := s.clients.GetByID(r.Context(), id)
	if err == nil && (s.tunnel == nil || device.UserID == nil || *device.UserID != user.ID) {
		err = store.ErrNotFound
	}
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return device, true
}
