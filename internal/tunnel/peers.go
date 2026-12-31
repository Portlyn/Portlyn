package tunnel

import (
	"context"
	"errors"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (m *Manager) BuildPeerSpecs(ctx context.Context) ([]PeerSpec, error) {
	specs, _, err := m.buildPeerState(ctx)
	return specs, err
}

func (m *Manager) BuildForwardRules(ctx context.Context) ([]ForwardRule, error) {
	_, rules, err := m.buildPeerState(ctx)
	return rules, err
}

func (m *Manager) buildPeerState(ctx context.Context) ([]PeerSpec, []ForwardRule, error) {
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	specs := make([]PeerSpec, 0, len(nodes))
	nodeRanges := make(map[uint][]netip.Prefix, len(nodes))
	taken := make(map[netip.Prefix]bool)
	for _, node := range nodes {
		pub := strings.TrimSpace(node.WGPublicKey)
		ip := strings.TrimSpace(node.WGTunnelIP)
		if pub == "" || ip == "" {
			continue
		}
		allowed := []string{ip + "/32"}
		// WireGuard gives a network to one peer only, the first node keeps it.
		for _, subnet := range parsePrefixes(splitCSV(node.AdvertisedSubnets)) {
			if !taken[subnet] {
				taken[subnet] = true
				allowed = append(allowed, subnet.String())
			}
		}
		specs = append(specs, PeerSpec{PublicKey: pub, PresharedKey: strings.TrimSpace(node.WGPresharedKey), AllowedIPs: allowed})
		nodeRanges[node.ID] = parsePrefixes(allowed)
	}
	var rules []ForwardRule
	if m.clients != nil {
		clients, err := m.clients.List(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, client := range clients {
			pub := strings.TrimSpace(client.WGPublicKey)
			ip := strings.TrimSpace(client.WGTunnelIP)
			if pub == "" || ip == "" || !client.Enabled {
				continue
			}
			specs = append(specs, PeerSpec{PublicKey: pub, AllowedIPs: []string{ip + "/32"}})
			clientAddr, err := netip.ParseAddr(ip)
			if err != nil {
				continue
			}
			clientPrefix := []netip.Prefix{netip.PrefixFrom(clientAddr, clientAddr.BitLen())}
			for _, nodeID := range parseUintCSV(client.AllowedNodeIDs) {
				ranges := chosenNetworks(client, nodeRanges[nodeID])
				if len(ranges) == 0 {
					continue
				}
				rules = append(rules,
					ForwardRule{Sources: clientPrefix, Destinations: ranges},
					ForwardRule{Sources: ranges, Destinations: clientPrefix},
				)
			}
		}
	}
	return specs, rules, nil
}

func (m *Manager) ClientSourcesForNode(ctx context.Context, nodeID uint) ([]string, error) {
	out := make([]string, 0)
	if m.clients == nil {
		return out, nil
	}
	clients, err := m.clients.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, client := range clients {
		ip := strings.TrimSpace(client.WGTunnelIP)
		if ip == "" || strings.TrimSpace(client.WGPublicKey) == "" || !client.Enabled {
			continue
		}
		for _, id := range parseUintCSV(client.AllowedNodeIDs) {
			if id == nodeID {
				out = append(out, ip)
				break
			}
		}
	}
	return out, nil
}

func parsePrefixes(values []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		if prefix, err := netip.ParsePrefix(strings.TrimSpace(value)); err == nil {
			out = append(out, prefix.Masked())
		}
	}
	return out
}

func parseUintCSV(value string) []uint {
	parts := splitCSV(value)
	out := make([]uint, 0, len(parts))
	for _, part := range parts {
		id, err := strconv.ParseUint(part, 10, strconv.IntSize)
		if err != nil || id == 0 {
			continue
		}
		out = append(out, uint(id))
	}
	return out
}

func (m *Manager) applyPeersLocked(ctx context.Context) error {
	if m.server == nil || !m.server.Started() {
		return nil
	}
	specs, rules, err := m.buildPeerState(ctx)
	if err != nil {
		return err
	}
	m.server.SetForwardRules(rules)
	return m.server.ApplyPeerSpecs(specs)
}

// PeerHandshakes returns when each public key last completed a handshake.
func (m *Manager) PeerHandshakes() map[string]time.Time {
	m.mu.Lock()
	server := m.server
	m.mu.Unlock()
	if server == nil {
		return nil
	}
	return server.PeerHandshakes()
}

func (m *Manager) ApplyPeers(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.applyPeersLocked(ctx)
}

// Tell sends a command to one node, if it is connected to this hub.
func (m *Manager) Tell(ctx context.Context, tunnelIP, command string) error {
	server := m.Server()
	if server == nil {
		return errors.New("tunnel: no server")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return server.Tell(ctx, tunnelIP, command)
}

func (m *Manager) tellLocked(ctx context.Context, command string, tunnelIPs ...string) {
	if m.server == nil || !m.server.Started() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, ip := range tunnelIPs {
		if ip != "" {
			wg.Go(func() { _ = m.server.Tell(ctx, ip, command) })
		}
	}
	wg.Wait()
}
