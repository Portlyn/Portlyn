package http

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"time"

	"portlyn/internal/domain"
)

const (
	// A connected node renews its handshake every two minutes.
	tunnelAliveFor = 3 * time.Minute

	maxLocalNetworks = 16
)

// tunnelView is what this hub sees of the tunnel right now.
type tunnelView struct {
	handshakes map[string]time.Time
	endpoint   string
	enabled    bool
	failed     bool
}

func (s *Server) tunnelView(ctx context.Context) tunnelView {
	if s.tunnel == nil {
		return tunnelView{}
	}
	view := tunnelView{handshakes: s.tunnel.PeerHandshakes(), failed: s.tunnel.StartError() != nil}
	if settings, err := s.appSettings.Get(ctx); err == nil {
		view.enabled, view.endpoint = settings.TunnelEnabled, domain.TunnelEndpoint(settings)
	}
	return view
}

func (s *Server) evaluateNodeStatus(node *domain.Node, view tunnelView) {
	seen := time.Now()
	if node.LastHeartbeatAt != nil && s.cfg.NodeOfflineAfter > 0 {
		node.Status = domain.NodeStatusOffline
		if time.Since(*node.LastHeartbeatAt) <= s.cfg.NodeOfflineAfter {
			node.Status = domain.NodeStatusOnline
			seen = *node.LastHeartbeatAt
		}
	}
	// Only the hub that the packets reach sees the handshake. The others go by
	// the last report of the node.
	if at, ok := view.handshakes[node.WGPublicKey]; ok && (node.WGLastHandshake == nil || at.After(*node.WGLastHandshake)) {
		node.WGLastHandshake = &at
		seen = time.Now()
	}
	if node.WGPublicKey != "" && view.endpoint != "" {
		node.WGEndpoint = view.endpoint
	}
	node.TunnelStatus = tunnelStatus(node, seen)
	node.TunnelProblem = ""
	if node.Status == domain.NodeStatusOnline && node.TunnelStatus != domain.TunnelStatusConnected {
		node.TunnelProblem = tunnelProblem(node, view)
	}
}

func tunnelStatus(node *domain.Node, seen time.Time) string {
	switch {
	case strings.TrimSpace(node.WGPublicKey) == "":
		return domain.TunnelStatusInactive
	case node.WGLastHandshake == nil:
		return domain.TunnelStatusProvisioned
	case seen.Sub(*node.WGLastHandshake) > tunnelAliveFor:
		return domain.TunnelStatusStale
	default:
		return domain.TunnelStatusConnected
	}
}

func tunnelProblem(node *domain.Node, view tunnelView) string {
	switch {
	case node.TunnelRevokedAt != nil:
		return domain.TunnelProblemRevoked
	case !view.enabled:
		return domain.TunnelProblemOff
	case view.failed:
		return domain.TunnelProblemFailed
	case node.TunnelStatus == domain.TunnelStatusInactive:
		return domain.TunnelProblemMissing
	default:
		return domain.TunnelProblemBlocked
	}
}

// reportedNetworks keeps the private IPv4 networks of what a node reports.
func reportedNetworks(values []string) string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() || prefix.Bits() < 8 {
			continue
		}
		if network := prefix.Masked().String(); !slices.Contains(out, network) && len(out) < maxLocalNetworks {
			out = append(out, network)
		}
	}
	return strings.Join(out, ",")
}
