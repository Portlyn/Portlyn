package http

import (
	"errors"
	"fmt"
	stdhttp "net/http"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/tunnel"
)

type tunnelStatusResponse struct {
	Enabled             bool   `json:"enabled"`
	Configured          bool   `json:"configured"`
	ServerPublicKey     string `json:"server_public_key,omitempty"`
	ServerEndpoint      string `json:"server_endpoint,omitempty"`
	ListenPort          int    `json:"listen_port,omitempty"`
	PortFixed           bool   `json:"port_fixed"`
	CIDR                string `json:"cidr,omitempty"`
	ServerTunnelIP      string `json:"server_tunnel_ip,omitempty"`
	ConfigPath          string `json:"config_path,omitempty"`
	Error               string `json:"error,omitempty"`
	DNSEnabled          bool   `json:"dns_enabled"`
	DNSResolver         string `json:"dns_resolver"`
	DevicesPerPerson    int    `json:"devices_per_person"`
	ConfiguredPeerCount int    `json:"configured_peer_count"`
	ConnectedPeerCount  int    `json:"connected_peer_count"`
}

type updateTunnelSettingsRequest struct {
	Enabled          *bool   `json:"enabled,omitempty"`
	ServerEndpoint   *string `json:"server_endpoint,omitempty"`
	ListenPort       *int    `json:"listen_port,omitempty" validate:"omitempty,min=1,max=65535"`
	CIDR             *string `json:"cidr,omitempty"`
	ServerTunnelIP   *string `json:"server_tunnel_ip,omitempty"`
	ConfigPath       *string `json:"config_path,omitempty"`
	DNSEnabled       *bool   `json:"dns_enabled,omitempty"`
	DNSResolver      *string `json:"dns_resolver,omitempty" validate:"omitempty,max=255"`
	DevicesPerPerson *int    `json:"devices_per_person,omitempty" validate:"omitempty,min=0,max=100"`
}

type bootstrapNodeRequest struct {
	ForceReissue bool     `json:"force_reissue,omitempty"`
	AllowedIPs   []string `json:"allowed_ips,omitempty"`
	PublicKey    string   `json:"public_key,omitempty"`
}

func (s *Server) handleGetTunnelSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	resp := s.tunnelStatus(settings)
	if s.nodes != nil {
		items, err := s.nodes.List(r.Context())
		if err != nil {
			s.internalError(w, err)
			return
		}
		view := s.tunnelView(r.Context())
		for i := range items {
			s.evaluateNodeStatus(&items[i], view)
			if strings.TrimSpace(items[i].WGPublicKey) != "" {
				resp.ConfiguredPeerCount++
			}
			if items[i].TunnelStatus == domain.TunnelStatusConnected {
				resp.ConnectedPeerCount++
			}
		}
	}
	writeJSON(w, stdhttp.StatusOK, resp)
}

func (s *Server) tunnelStatus(settings *domain.AppSettings) tunnelStatusResponse {
	resp := tunnelStatusResponse{
		Enabled:          settings.TunnelEnabled,
		Configured:       strings.TrimSpace(settings.TunnelServerPublicKey) != "" && strings.TrimSpace(settings.TunnelServerEndpoint) != "",
		ServerPublicKey:  settings.TunnelServerPublicKey,
		ServerEndpoint:   settings.TunnelServerEndpoint,
		ListenPort:       settings.TunnelListenPort,
		PortFixed:        s.tunnelPortFixed(settings),
		CIDR:             settings.TunnelCIDR,
		ServerTunnelIP:   settings.TunnelServerTunnelIP,
		ConfigPath:       settings.TunnelConfigPath,
		DNSEnabled:       settings.TunnelDNSEnabled,
		DNSResolver:      settings.TunnelDNSResolver,
		DevicesPerPerson: settings.DevicesPerPerson,
	}
	if s.tunnel != nil {
		if err := s.tunnel.StartError(); err != nil {
			resp.Error = err.Error()
		}
	}
	return resp
}

// tunnelPortFixed is true in a container, where only this port is published.
// Whoever changed it before runs a setup of their own.
func (s *Server) tunnelPortFixed(settings *domain.AppSettings) bool {
	return s.inContainer && (settings.TunnelListenPort == 0 || settings.TunnelListenPort == domain.DefaultTunnelPort)
}

func (s *Server) handleUpdateTunnelSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req updateTunnelSettingsRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if s.tunnel == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "tunnel_unavailable", "tunnel manager is not configured")
		return
	}
	current, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if req.ListenPort != nil && *req.ListenPort != domain.DefaultTunnelPort && s.tunnelPortFixed(current) {
		writeError(w, stdhttp.StatusBadRequest, "tunnel_port_fixed", "the port inside the container is fixed; publish another one with PORTLYN_TUNNEL_PORT")
		return
	}
	if req.ServerEndpoint != nil && strings.TrimSpace(*req.ServerEndpoint) != current.TunnelServerEndpoint {
		if err := s.checkEndpoint(r.Context(), *req.ServerEndpoint); err != nil {
			s.tunnelError(w, err)
			return
		}
	}
	settings, err := s.tunnel.UpdateSettings(r.Context(), tunnel.SettingsChange{
		Enabled:          req.Enabled,
		Endpoint:         req.ServerEndpoint,
		ListenPort:       req.ListenPort,
		CIDR:             req.CIDR,
		ServerTunnelIP:   req.ServerTunnelIP,
		ConfigPath:       req.ConfigPath,
		DNSEnabled:       req.DNSEnabled,
		DNSResolver:      req.DNSResolver,
		DevicesPerPerson: req.DevicesPerPerson,
	})
	if err != nil {
		s.tunnelError(w, err)
		return
	}
	s.logTunnelSettings(r, settings)
	writeJSON(w, stdhttp.StatusOK, s.tunnelStatus(settings))
}

func (s *Server) logTunnelSettings(r *stdhttp.Request, settings *domain.AppSettings) {
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "tunnel_settings", nil, map[string]any{
		"enabled":            settings.TunnelEnabled,
		"endpoint":           settings.TunnelServerEndpoint,
		"listen_port":        settings.TunnelListenPort,
		"cidr":               settings.TunnelCIDR,
		"dns_enabled":        settings.TunnelDNSEnabled,
		"dns_resolver":       settings.TunnelDNSResolver,
		"devices_per_person": settings.DevicesPerPerson,
	})
}

func (s *Server) tunnelError(w stdhttp.ResponseWriter, err error) {
	if setting, ok := errors.AsType[*tunnel.SettingError](err); ok {
		writeError(w, stdhttp.StatusConflict, setting.Code, setting.Message)
		return
	}
	s.internalError(w, err)
}

func (s *Server) handleNodeSelfBootstrap(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if !s.requireNodeSecureTransport(w, r) {
		return
	}
	if s.tunnel == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "tunnel_unavailable", "tunnel manager is not configured")
		return
	}
	node, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	if !s.authorizeNodeHeartbeat(r, node) {
		if !s.enforceNodeRateLimit(w, r, "node_heartbeat_auth_fail", s.cfg.NodeHeartbeatAuthFailRateLimit, s.cfg.NodeHeartbeatAuthFailRateWindow) {
			return
		}
		writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing or invalid node token")
		return
	}
	if !s.enforceNodeRateLimit(w, r, fmt.Sprintf("node_bootstrap:%d", node.ID), nodeHeartbeatRateLimit, nodeHeartbeatRateWindow) {
		return
	}
	var req bootstrapNodeRequest
	_ = decodeStrictJSON(r, &req)
	if strings.TrimSpace(req.PublicKey) == "" {
		writeError(w, stdhttp.StatusBadRequest, "missing_public_key", "public_key is required")
		return
	}
	if err := tunnel.ValidatePublicKey(strings.TrimSpace(req.PublicKey)); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "invalid_public_key", "public_key is not a valid wireguard key")
		return
	}
	result, err := s.tunnel.BootstrapNode(r.Context(), node.ID, tunnel.BootstrapOptions{
		ForceReissue:     true,
		ClientAllowedIPs: req.AllowedIPs,
		ClientPublicKey:  strings.TrimSpace(req.PublicKey),
	})
	if err != nil {
		if errors.Is(err, tunnel.ErrPoolExhausted) {
			writeError(w, stdhttp.StatusConflict, "pool_exhausted", "tunnel ip pool is exhausted")
			return
		}
		if errors.Is(err, tunnel.ErrInvalidServerSettings) {
			writeError(w, stdhttp.StatusPreconditionFailed, "tunnel_not_configured", "tunnel server settings are incomplete")
			return
		}
		if errors.Is(err, tunnel.ErrTunnelRevoked) {
			writeError(w, stdhttp.StatusForbidden, "tunnel_revoked", "the tunnel of this node was revoked; create a new install command for it")
			return
		}
		if errors.Is(err, tunnel.ErrAllowedIPsNotPermitted) {
			writeError(w, stdhttp.StatusBadRequest, "invalid_allowed_ips", "requested allowed_ips are not permitted for this node")
			return
		}
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, nil, "tunnel_self_bootstrap", "node", &node.ID, map[string]any{
		"tunnel_ip": result.Node.WGTunnelIP,
	})
	writeJSON(w, stdhttp.StatusOK, map[string]any{
		"node_id":            result.Node.ID,
		"tunnel_ip":          result.Node.WGTunnelIP,
		"server_public_key":  result.ClientBundle.ServerPublicKey,
		"server_endpoint":    result.ClientBundle.ServerEndpoint,
		"server_tunnel_ip":   result.ServerTunnelIP,
		"preshared_key":      result.ClientBundle.PresharedKey,
		"allowed_ips":        result.ClientBundle.AllowedIPs,
		"keepalive":          result.ClientBundle.Keepalive,
		"advertised_subnets": result.AdvertisedSubnets,
	})
}

func (s *Server) handleRevokeNodeTunnel(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.tunnel == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, "tunnel_unavailable", "tunnel manager is not configured")
		return
	}
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.enrollmentTokens.DeleteUnusedForNode(r.Context(), id); err != nil {
		s.internalError(w, err)
		return
	}
	if err := s.tunnel.RevokeNode(r.Context(), id); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "tunnel_revoke", "node", &id, nil)
	w.WriteHeader(stdhttp.StatusNoContent)
}
