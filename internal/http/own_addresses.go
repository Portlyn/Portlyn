package http

import (
	"context"
	"net/netip"
	"slices"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/limits"
)

// ownerOf names what of the own network an address belongs to. It is empty for
// strangers. A named network that some list blocks is one of strangers too.
func (s *Server) ownerOf(ctx context.Context, network netip.Prefix, lists blockLists) (string, error) {
	overlaps := func(prefixes []netip.Prefix) bool { return slices.ContainsFunc(prefixes, network.Overlaps) }
	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return "", err
	}
	seen, err := s.namedNetworks.NodeAddresses(ctx)
	if err != nil {
		return "", err
	}
	for _, node := range nodes {
		local := limits.ParseLists([]string{node.WGTunnelIP}, nil).Allow
		for _, item := range seen {
			if item.NodeID == node.ID && s.networks.Recent(item) {
				local = append(local, limits.ParseLists([]string{item.Address}, nil).Allow...)
			}
		}
		if overlaps(local) {
			return "the node " + node.Name, nil
		}
	}
	if s.tunnel != nil && s.tunnel.Server() != nil {
		endpoints := s.tunnel.Server().PeerEndpoints()
		devices, err := s.clients.List(ctx)
		if err != nil {
			return "", err
		}
		for _, device := range devices {
			if addr, connected := endpoints[device.WGPublicKey]; connected && device.Enabled && network.Contains(addr.Unmap().WithZone("")) {
				return "the device " + device.Name, nil
			}
		}
	}
	named, err := s.namedNetworks.List(ctx)
	if err != nil {
		return "", err
	}
	blocked := lists.blockedNetworks()
	for _, item := range named {
		if !slices.Contains(blocked, item.ID) && overlaps(s.networks.Prefixes(item.ID)) {
			return "the network " + item.Name, nil
		}
	}
	if geoip.IsLocal(network.Addr()) {
		return "a private network", nil
	}
	return "", nil
}

func (l blockLists) blockedNetworks() []uint {
	var ids []uint
	add := func(list domain.JSONStringSlice) { ids = append(ids, limits.ParseLists(nil, list).BlockNamed...) }
	for _, item := range l.domains {
		add(item.IPBlocklist)
	}
	for _, item := range l.ports {
		add(item.IPBlocklist)
	}
	return ids
}
