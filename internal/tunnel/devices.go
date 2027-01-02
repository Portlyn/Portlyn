package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"portlyn/internal/domain"
)

// ErrNetworkNotOffered means that no chosen node announces the network.
var ErrNetworkNotOffered = errors.New("no chosen node announces this network")

// DeviceAccess says what a device may reach. Without networks it is
// everything its nodes announce, now and later. A change with nil networks
// keeps the current ones.
type DeviceAccess struct {
	NodeIDs  []uint
	Networks []string
}

// NewDevice belongs to nobody without a user. Ports limit what it reaches
// behind the nodes, nothing means all.
type NewDevice struct {
	Name        string
	Description string
	UserID      *uint
	Access      DeviceAccess
	Ports       string
}

type DeviceChange struct {
	Name        *string
	Description *string
	Access      *DeviceAccess
	Ports       *string
	// UserID gives the device to a person, 0 takes it away again.
	UserID  *uint
	Enabled *bool
}

func (m *Manager) ProvisionClient(ctx context.Context, name, description string, access DeviceAccess) (*ClientBundle, *domain.Client, error) {
	return m.Provision(ctx, NewDevice{Name: name, Description: description, Access: access})
}

func (m *Manager) Provision(ctx context.Context, device NewDevice) (*ClientBundle, *domain.Client, error) {
	return m.provision(ctx, device, false)
}

func (m *Manager) provision(ctx context.Context, device NewDevice, limited bool) (*ClientBundle, *domain.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	settings, err := m.settings.Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(settings.TunnelServerPublicKey) == "" || strings.TrimSpace(settings.TunnelServerEndpoint) == "" {
		return nil, nil, ErrInvalidServerSettings
	}
	if limited {
		if err := m.checkDeviceLimit(ctx, settings, *device.UserID); err != nil {
			return nil, nil, err
		}
	}
	ports, err := ParsePorts(device.Ports)
	if err != nil {
		return nil, nil, err
	}
	pool, err := m.loadPool(ctx, settings)
	if err != nil {
		return nil, nil, err
	}
	assignedIP, err := pool.Allocate()
	if err != nil {
		return nil, nil, err
	}
	client := &domain.Client{
		Name:        strings.TrimSpace(device.Name),
		Description: strings.TrimSpace(device.Description),
		UserID:      device.UserID,
		Ports:       formatPorts(ports),
		WGTunnelIP:  assignedIP.String(),
		Enabled:     true,
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	if err := setAccess(client, device.Access, nodes); err != nil {
		return nil, nil, err
	}
	bundle, err := issueConfig(client, settings, nodes)
	if err != nil {
		return nil, nil, err
	}
	if err := m.clients.Create(ctx, client); err != nil {
		return nil, nil, err
	}
	_ = m.applyPeersLocked(ctx)
	return bundle, client, nil
}

// UpdateClient changes a device. Its config stays valid, a new one is only
// needed to reach networks that the old one does not contain, and when the
// device is taken from somebody, who still has the old one.
func (m *Manager) UpdateClient(ctx context.Context, clientID uint, change DeviceChange) (*domain.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	client, err := m.clients.GetByID(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if change.Name != nil {
		client.Name = strings.TrimSpace(*change.Name)
	}
	if change.Description != nil {
		client.Description = strings.TrimSpace(*change.Description)
	}
	if change.Ports != nil {
		ports, err := ParsePorts(*change.Ports)
		if err != nil {
			return nil, err
		}
		client.Ports = formatPorts(ports)
	}
	if change.UserID != nil {
		before := client.UserID
		client.UserID = nil
		if *change.UserID != 0 {
			client.UserID = change.UserID
		}
		if before != nil && (client.UserID == nil || *before != *client.UserID) {
			client.WGPublicKey = ""
		}
	}
	if change.Enabled != nil {
		client.Enabled = *change.Enabled
	}
	if change.Access != nil {
		nodes, err := m.nodes.List(ctx)
		if err != nil {
			return nil, err
		}
		access := *change.Access
		if access.Networks == nil {
			access.Networks = splitCSV(client.Networks)
		}
		if err := setAccess(client, access, nodes); err != nil {
			return nil, err
		}
	}
	if err := m.clients.Update(ctx, client); err != nil {
		return nil, err
	}
	return client, m.applyPeersLocked(ctx)
}

func (m *Manager) RotateClient(ctx context.Context, clientID uint) (*ClientBundle, *domain.Client, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	settings, err := m.settings.Get(ctx)
	if err != nil {
		return nil, nil, err
	}
	client, err := m.clients.GetByID(ctx, clientID)
	if err != nil {
		return nil, nil, err
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return nil, nil, err
	}
	bundle, err := issueConfig(client, settings, nodes)
	if err != nil {
		return nil, nil, err
	}
	if err := m.clients.Update(ctx, client); err != nil {
		return nil, nil, err
	}
	_ = m.applyPeersLocked(ctx)
	return bundle, client, nil
}

func (m *Manager) RevokeClient(ctx context.Context, clientID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.clients.Delete(ctx, clientID); err != nil {
		return err
	}
	return m.applyPeersLocked(ctx)
}

// MarkOutdated flags the devices whose config no longer matches the hub.
func (m *Manager) MarkOutdated(ctx context.Context, clients []domain.Client) error {
	settings, err := m.settings.Get(ctx)
	if err != nil {
		return err
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return err
	}
	for i := range clients {
		clients[i].Outdated = outdated(clients[i], settings, nodes)
	}
	return nil
}

func outdated(client domain.Client, settings *domain.AppSettings, nodes []domain.Node) bool {
	if client.WGPublicKey == "" || client.IssuedConfig != "" && client.IssuedConfig != domain.IssuedConfig(settings, client.WGTunnelIP) {
		return true
	}
	known := parsePrefixes(splitCSV(client.WGAllowedIPs))
	// Devices from before the services were served in the tunnel work as they
	// are. They need the address of the hub once it has something for them.
	if client.UserID != nil || settings.TunnelDNSEnabled {
		if hub, err := netip.ParsePrefix(hubNetwork(settings)); err == nil && !covered(hub, known) {
			return true
		}
	}
	return slices.ContainsFunc(parsePrefixes(networksOf(client, nodes)), func(network netip.Prefix) bool {
		return !covered(network, known)
	})
}

// issueConfig gives the device a new key and everything the hub knows today.
func issueConfig(client *domain.Client, settings *domain.AppSettings, nodes []domain.Node) (*ClientBundle, error) {
	keys, err := GenerateKeyPair()
	if err != nil {
		return nil, err
	}
	networks := networksOf(*client, nodes)
	if hub, err := netip.ParsePrefix(hubNetwork(settings)); err == nil && !covered(hub, parsePrefixes(networks)) {
		networks = append(networks, hub.String())
	}
	dns := ""
	if settings.TunnelDNSEnabled {
		dns = strings.TrimSpace(settings.TunnelServerTunnelIP)
	}
	client.WGPublicKey = keys.PublicKey
	client.WGAllowedIPs = strings.Join(networks, ",")
	client.IssuedConfig = domain.IssuedConfig(settings, client.WGTunnelIP)
	client.TunnelStatus = domain.TunnelStatusProvisioned
	return &ClientBundle{
		PrivateKey:      keys.PrivateKey,
		PublicKey:       keys.PublicKey,
		Address:         client.WGTunnelIP + "/32",
		DNS:             dns,
		ServerPublicKey: settings.TunnelServerPublicKey,
		ServerEndpoint:  domain.TunnelEndpoint(settings),
		AllowedIPs:      networks,
		Keepalive:       25,
	}, nil
}

func hubNetwork(settings *domain.AppSettings) string {
	return strings.TrimSpace(settings.TunnelServerTunnelIP) + "/32"
}

func setAccess(client *domain.Client, access DeviceAccess, nodes []domain.Node) error {
	client.AllowedNodeIDs = joinUintCSV(access.NodeIDs)
	client.Networks = ""
	offered := parsePrefixes(networksOf(*client, nodes))
	chosen := make([]string, 0, len(access.Networks))
	for _, raw := range access.Networks {
		network, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil || !covered(network.Masked(), offered) {
			return fmt.Errorf("%w: %s", ErrNetworkNotOffered, raw)
		}
		chosen = append(chosen, network.Masked().String())
	}
	client.Networks = strings.Join(chosen, ",")
	return nil
}

// networksOf lists what a device reaches through its nodes.
func networksOf(client domain.Client, nodes []domain.Node) []string {
	if chosen := splitCSV(client.Networks); len(chosen) > 0 {
		return chosen
	}
	ids := parseUintCSV(client.AllowedNodeIDs)
	out := make([]string, 0)
	for _, node := range nodes {
		if !slices.Contains(ids, node.ID) {
			continue
		}
		for _, subnet := range splitCSV(node.AdvertisedSubnets) {
			if !slices.Contains(out, subnet) {
				out = append(out, subnet)
			}
		}
	}
	return out
}

// chosenNetworks narrows the ranges of a node down to what the device may use.
func chosenNetworks(client domain.Client, ranges []netip.Prefix) []netip.Prefix {
	chosen := parsePrefixes(splitCSV(client.Networks))
	if len(chosen) == 0 {
		return ranges
	}
	return slices.DeleteFunc(chosen, func(network netip.Prefix) bool { return !covered(network, ranges) })
}

func covered(network netip.Prefix, by []netip.Prefix) bool {
	return slices.ContainsFunc(by, func(wider netip.Prefix) bool {
		return wider.Bits() <= network.Bits() && wider.Contains(network.Addr())
	})
}

func joinUintCSV(values []uint) string {
	parts := make([]string, 0, len(values))
	for _, v := range values {
		parts = append(parts, fmt.Sprintf("%d", v))
	}
	return strings.Join(parts, ",")
}
