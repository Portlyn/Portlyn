package http

import (
	"context"
	"fmt"
	"net"
	stdhttp "net/http"
	"net/url"
	"strconv"
	"strings"

	"portlyn/internal/domain"
)

type tunnelTargetItem struct {
	ServiceID  uint   `json:"service_id"`
	ListenPort int    `json:"listen_port"`
	LocalAddr  string `json:"local_addr"`
}

// nodeTunnelInfo is what the hub knows about the tunnel of the node. The agent
// reconnects when it differs from what it uses.
type nodeTunnelInfo struct {
	PublicKey       string   `json:"public_key"`
	Revoked         bool     `json:"revoked"`
	TunnelIP        string   `json:"tunnel_ip"`
	ServerPublicKey string   `json:"server_public_key"`
	ServerEndpoint  string   `json:"server_endpoint"`
	AllowedIPs      []string `json:"allowed_ips"`
}

type tunnelTargetsResponse struct {
	Targets           []tunnelTargetItem      `json:"targets"`
	PortForwards      []tunnelPortForwardItem `json:"port_forwards"`
	AdvertisedSubnets []string                `json:"advertised_subnets"`
	ServerTunnelIP    string                  `json:"server_tunnel_ip,omitempty"`
	AllowedSources    []string                `json:"allowed_sources"`
	Tunnel            nodeTunnelInfo          `json:"tunnel"`
}

func (s *Server) handleNodeTunnelTargets(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if !s.requireNodeSecureTransport(w, r) {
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
	if !s.enforceNodeRateLimit(w, r, fmt.Sprintf("node_tunnel_targets:%d", node.ID), nodeHeartbeatRateLimit, nodeHeartbeatRateWindow) {
		return
	}
	answer, err := s.tunnelTargets(r.Context(), node)
	if err != nil {
		s.internalError(w, err)
		return
	}
	s.nodePolls.record(node.ID, r.URL.Query().Get("port_forwards") == "1", answer.PortForwards)
	s.nodeChanges.sent(node.ID, answer)
	writeJSON(w, stdhttp.StatusOK, answer)
}

func (s *Server) tunnelTargets(ctx context.Context, node *domain.Node) (tunnelTargetsResponse, error) {
	answer := tunnelTargetsResponse{
		Targets:           []tunnelTargetItem{},
		AdvertisedSubnets: splitSubnetCSV(node.AdvertisedSubnets),
		AllowedSources:    []string{},
	}
	services, err := s.services.List(ctx)
	if err != nil {
		return answer, err
	}
	for _, service := range services {
		if service.NodeID == nil || *service.NodeID != node.ID {
			continue
		}
		if address, ok := localTarget(service.TargetURL); ok {
			answer.Targets = append(answer.Targets, tunnelTargetItem{
				ServiceID:  service.ID,
				ListenPort: domain.ServiceTunnelPort(service.ID),
				LocalAddr:  address,
			})
		}
	}
	if answer.PortForwards, err = s.tunnelPortForwards(ctx, node.ID); err != nil {
		return answer, err
	}
	if s.tunnel != nil {
		if answer.AllowedSources, err = s.tunnel.ClientSourcesForNode(ctx, node.ID); err != nil {
			return answer, err
		}
	}
	settings, err := s.appSettings.Get(ctx)
	if err != nil {
		return answer, err
	}
	answer.ServerTunnelIP = strings.TrimSpace(settings.TunnelServerTunnelIP)
	answer.Tunnel = nodeTunnelInfo{
		PublicKey:       strings.TrimSpace(node.WGPublicKey),
		Revoked:         node.TunnelRevokedAt != nil,
		TunnelIP:        strings.TrimSpace(node.WGTunnelIP),
		ServerPublicKey: strings.TrimSpace(settings.TunnelServerPublicKey),
		ServerEndpoint:  domain.TunnelEndpoint(settings),
		AllowedIPs:      []string{strings.TrimSpace(settings.TunnelCIDR)},
	}
	return answer, nil
}

func localTarget(target string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(target))
	if err != nil {
		return "", false
	}
	rawPort := parsed.Port()
	if rawPort == "" {
		rawPort = "80"
		if strings.EqualFold(parsed.Scheme, "https") {
			rawPort = "443"
		}
	}
	if port, err := strconv.Atoi(rawPort); err != nil || port <= 0 || port > 65535 {
		return "", false
	}
	host := parsed.Hostname()
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, rawPort), true
}

func splitSubnetCSV(value string) []string {
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
