package http

import (
	"errors"
	stdhttp "net/http"
	"net/netip"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/tunnel"
)

type createClientRequest struct {
	Name           string   `json:"name" validate:"required,max=255"`
	Description    string   `json:"description,omitempty" validate:"omitempty,max=1024"`
	AllowedNodeIDs []uint   `json:"allowed_node_ids,omitempty" validate:"max=64"`
	Networks       []string `json:"networks,omitempty" validate:"max=64"`
	Ports          string   `json:"ports,omitempty" validate:"max=512"`
	UserID         uint     `json:"user_id,omitempty"`
}

type updateClientRequest struct {
	Name           *string   `json:"name" validate:"omitempty,min=1,max=255"`
	Description    *string   `json:"description" validate:"omitempty,max=1024"`
	AllowedNodeIDs *[]uint   `json:"allowed_node_ids" validate:"omitempty,max=64"`
	Networks       *[]string `json:"networks" validate:"omitempty,max=64"`
	Ports          *string   `json:"ports" validate:"omitempty,max=512"`
	UserID         *uint     `json:"user_id"`
	Enabled        *bool     `json:"enabled"`
}

type clientConfigResponse struct {
	Client     *domain.Client `json:"client"`
	ConfigText string         `json:"config_text"`
	Address    string         `json:"address"`
	AllowedIPs []string       `json:"allowed_ips"`
}

func (s *Server) handleListClients(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.clients == nil {
		writeJSON(w, stdhttp.StatusOK, []domain.Client{})
		return
	}
	items, err := s.clients.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if s.tunnel != nil {
		if err := s.tunnel.MarkOutdated(r.Context(), items); err != nil {
			s.internalError(w, err)
			return
		}
		handshakes := s.tunnel.PeerHandshakes()
		for i := range items {
			if at, ok := handshakes[items[i].WGPublicKey]; ok {
				items[i].WGLastHandshake = &at
			}
		}
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

func (s *Server) handleCreateClient(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.tunnel == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "tunnel_unavailable", "tunnel manager is not configured")
		return
	}
	var req createClientRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	device := tunnel.NewDevice{
		Name: req.Name, Description: req.Description, Ports: req.Ports,
		Access: tunnel.DeviceAccess{NodeIDs: req.AllowedNodeIDs, Networks: req.Networks},
	}
	if _, err := tunnel.ParsePorts(req.Ports); err != nil {
		s.deviceError(w, err)
		return
	}
	if req.UserID != 0 {
		if !s.checkDeviceOwner(w, r, req.UserID) {
			return
		}
		device.UserID = &req.UserID
	}
	if !s.ensureTunnel(w, r) {
		return
	}
	bundle, client, err := s.tunnel.Provision(r.Context(), device)
	if err != nil {
		s.deviceError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "create", "client", &client.ID, map[string]any{
		"name":      client.Name,
		"tunnel_ip": client.WGTunnelIP,
		"user_id":   client.UserID,
	})
	writeJSON(w, stdhttp.StatusCreated, configResponse(client, bundle))
}

func (s *Server) handleUpdateClient(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.tunnel == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "tunnel_unavailable", "tunnel manager is not configured")
		return
	}
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	var req updateClientRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if req.UserID != nil && *req.UserID != 0 && !s.checkDeviceOwner(w, r, *req.UserID) {
		return
	}
	change := tunnel.DeviceChange{Name: req.Name, Description: req.Description, Ports: req.Ports, UserID: req.UserID, Enabled: req.Enabled}
	if req.AllowedNodeIDs != nil {
		change.Access = &tunnel.DeviceAccess{NodeIDs: *req.AllowedNodeIDs}
		if req.Networks != nil {
			change.Access.Networks = *req.Networks
		}
	} else if req.Networks != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "networks need allowed_node_ids")
		return
	}
	client, err := s.tunnel.UpdateClient(r.Context(), id, change)
	if err != nil {
		s.deviceError(w, err)
		return
	}
	items := []domain.Client{*client}
	if err := s.tunnel.MarkOutdated(r.Context(), items); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "client", &client.ID, map[string]any{
		"name":             client.Name,
		"allowed_node_ids": client.AllowedNodeIDs,
		"networks":         client.Networks,
		"ports":            client.Ports,
		"user_id":          client.UserID,
		"enabled":          client.Enabled,
	})
	writeJSON(w, stdhttp.StatusOK, items[0])
}

func (s *Server) handleRotateClient(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.tunnel == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "tunnel_unavailable", "tunnel manager is not configured")
		return
	}
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	bundle, client, err := s.tunnel.RotateClient(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "rotate", "client", &client.ID, nil)
	writeJSON(w, stdhttp.StatusOK, configResponse(client, bundle))
}

func (s *Server) handleDeleteClient(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.tunnel == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "tunnel_unavailable", "tunnel manager is not configured")
		return
	}
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.tunnel.RevokeClient(r.Context(), id); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "client", &id, map[string]any{"id": id})
	w.WriteHeader(stdhttp.StatusNoContent)
}

func configResponse(client *domain.Client, bundle *tunnel.ClientBundle) clientConfigResponse {
	return clientConfigResponse{
		Client:     client,
		ConfigText: tunnel.RenderClientConfig(*bundle),
		Address:    bundle.Address,
		AllowedIPs: bundle.AllowedIPs,
	}
}

func (s *Server) checkDeviceOwner(w stdhttp.ResponseWriter, r *stdhttp.Request, userID uint) bool {
	if _, err := s.users.GetByID(r.Context(), userID); errors.Is(err, store.ErrNotFound) {
		writeError(w, stdhttp.StatusBadRequest, "user_not_found", "this person does not exist")
		return false
	} else if err != nil {
		s.internalError(w, err)
		return false
	}
	return true
}

func (s *Server) deviceError(w stdhttp.ResponseWriter, err error) {
	if setting, ok := errors.AsType[*tunnel.SettingError](err); ok {
		writeError(w, stdhttp.StatusBadRequest, setting.Code, setting.Message)
		return
	}
	switch {
	case errors.Is(err, tunnel.ErrNetworkNotOffered):
		writeError(w, stdhttp.StatusBadRequest, "network_not_offered", err.Error())
	case errors.Is(err, tunnel.ErrInvalidServerSettings):
		writeError(w, stdhttp.StatusPreconditionFailed, "tunnel_not_configured", "enable and configure the tunnel server first")
	case errors.Is(err, tunnel.ErrPoolExhausted):
		writeError(w, stdhttp.StatusConflict, "pool_exhausted", "tunnel ip pool is exhausted")
	case errors.Is(err, tunnel.ErrTooManyDevices):
		writeError(w, stdhttp.StatusConflict, "too_many_devices", err.Error())
	default:
		s.handleStoreError(w, err)
	}
}

// applyDevices opens or closes the tunnel for the devices of a person.
func (s *Server) applyDevices(r *stdhttp.Request) {
	if s.tunnel == nil {
		return
	}
	if err := s.tunnel.ApplyPeers(r.Context()); err != nil {
		s.logger.Warn("tunnel: apply devices", "error", err)
	}
	s.nodeChanges.request()
}

func normalizeSubnetCSV(value string) (string, error) {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(trimmed)
		if err != nil {
			return "", err
		}
		out = append(out, prefix.Masked().String())
	}
	return strings.Join(out, ","), nil
}
