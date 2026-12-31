package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"portlyn/internal/domain"
)

var (
	ErrNodeAlreadyProvisioned = errors.New("node already has a tunnel assignment")
	ErrInvalidServerSettings  = errors.New("tunnel server settings are invalid")
	ErrPeerKeyDuplicate       = errors.New("wireguard public key already in use")
	ErrAllowedIPsNotPermitted = errors.New("requested allowed_ips fall outside the tunnel CIDR")
	ErrTunnelRevoked          = errors.New("the tunnel of this node was revoked")
)

func validateClientAllowedIPs(requested []string, tunnelCIDR string, advertised []string) ([]string, error) {
	tunnelPrefix, err := netip.ParsePrefix(strings.TrimSpace(tunnelCIDR))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid tunnel CIDR", ErrInvalidServerSettings)
	}
	allowedRanges := []netip.Prefix{tunnelPrefix.Masked()}
	for _, adv := range advertised {
		if prefix, parseErr := netip.ParsePrefix(strings.TrimSpace(adv)); parseErr == nil {
			allowedRanges = append(allowedRanges, prefix.Masked())
		}
	}
	out := make([]string, 0, len(requested))
	for _, raw := range requested {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(entry)
		if err != nil {
			addr, addrErr := netip.ParseAddr(entry)
			if addrErr != nil {
				return nil, fmt.Errorf("%w: %q", ErrAllowedIPsNotPermitted, entry)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		prefix = prefix.Masked()
		permitted := false
		for _, allowed := range allowedRanges {
			if allowed.Bits() <= prefix.Bits() && allowed.Contains(prefix.Addr()) {
				permitted = true
				break
			}
		}
		if !permitted {
			return nil, fmt.Errorf("%w: %q", ErrAllowedIPsNotPermitted, entry)
		}
		out = append(out, prefix.String())
	}
	if len(out) == 0 {
		return []string{tunnelPrefix.Masked().String()}, nil
	}
	return out, nil
}

func (m *Manager) ensureUniquePeerKey(ctx context.Context, key string, excludeNodeID, excludeClientID uint) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return err
	}
	for _, n := range nodes {
		if n.ID == excludeNodeID {
			continue
		}
		if strings.TrimSpace(n.WGPublicKey) == key {
			return ErrPeerKeyDuplicate
		}
	}
	if m.clients != nil {
		clients, err := m.clients.List(ctx)
		if err != nil {
			return err
		}
		for _, c := range clients {
			if c.ID == excludeClientID {
				continue
			}
			if strings.TrimSpace(c.WGPublicKey) == key {
				return ErrPeerKeyDuplicate
			}
		}
	}
	return nil
}

type NodeRepo interface {
	List(ctx context.Context) ([]domain.Node, error)
	GetByID(ctx context.Context, id uint) (*domain.Node, error)
	Update(ctx context.Context, node *domain.Node) error
}

type SettingsRepo interface {
	Get(ctx context.Context) (*domain.AppSettings, error)
	Upsert(ctx context.Context, settings *domain.AppSettings) error
}

type ClientRepo interface {
	List(ctx context.Context) ([]domain.Client, error)
	Create(ctx context.Context, client *domain.Client) error
	GetByID(ctx context.Context, id uint) (*domain.Client, error)
	GetByTunnelIP(ctx context.Context, address string) (*domain.Client, error)
	Update(ctx context.Context, client *domain.Client) error
	Delete(ctx context.Context, id uint) error
}

type Manager struct {
	mu       sync.Mutex
	nodes    NodeRepo
	clients  ClientRepo
	settings SettingsRepo
	people   PeopleRepo
	server   *Server
	startErr error
	// rehearsal is set for managers that only work on a transaction.
	rehearsal *serverState
}

func NewManager(nodes NodeRepo, clients ClientRepo, settings SettingsRepo) *Manager {
	return &Manager{nodes: nodes, clients: clients, settings: settings}
}

func (m *Manager) AttachServer(server *Server) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.server = server
}

func (m *Manager) Server() *Server {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.server
}

func (m *Manager) EnsureServerKey(ctx context.Context) (*domain.AppSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureServerKeyLocked(ctx)
}

func (m *Manager) ensureServerKeyLocked(ctx context.Context) (*domain.AppSettings, error) {
	current, err := m.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	created, err := fillServerIdentity(current)
	if err != nil || !created {
		return current, err
	}
	return current, m.settings.Upsert(ctx, current)
}

func fillServerIdentity(settings *domain.AppSettings) (created bool, err error) {
	if strings.TrimSpace(settings.TunnelServerPrivateKey) != "" && strings.TrimSpace(settings.TunnelServerPublicKey) != "" {
		return false, nil
	}
	keys, err := GenerateKeyPair()
	if err != nil {
		return false, err
	}
	settings.TunnelServerPrivateKey = keys.PrivateKey
	settings.TunnelServerPublicKey = keys.PublicKey
	if settings.TunnelListenPort <= 0 {
		settings.TunnelListenPort = domain.DefaultTunnelPort
	}
	if strings.TrimSpace(settings.TunnelCIDR) == "" {
		settings.TunnelCIDR = "10.42.0.0/16"
	}
	if strings.TrimSpace(settings.TunnelServerTunnelIP) == "" {
		settings.TunnelServerTunnelIP = "10.42.0.1"
	}
	return true, nil
}

func (m *Manager) loadPool(ctx context.Context, settings *domain.AppSettings) (*IPPool, error) {
	serverAddr, err := netip.ParseAddr(strings.TrimSpace(settings.TunnelServerTunnelIP))
	if err != nil {
		return nil, fmt.Errorf("parse server tunnel ip: %w", err)
	}
	pool, err := NewIPPool(strings.TrimSpace(settings.TunnelCIDR), serverAddr)
	if err != nil {
		return nil, err
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, node := range nodes {
		raw := strings.TrimSpace(node.WGTunnelIP)
		if raw == "" {
			continue
		}
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			continue
		}
		_ = pool.MarkAllocated(addr)
	}
	if m.clients != nil {
		clients, err := m.clients.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, client := range clients {
			raw := strings.TrimSpace(client.WGTunnelIP)
			if raw == "" {
				continue
			}
			addr, err := netip.ParseAddr(raw)
			if err != nil {
				continue
			}
			_ = pool.MarkAllocated(addr)
		}
	}
	return pool, nil
}

type BootstrapResult struct {
	Node              *domain.Node
	ClientConfig      string
	ClientBundle      ClientBundle
	ServerPublicKey   string
	ServerTunnelIP    string
	AdvertisedSubnets []string
}

func (m *Manager) ServerReady(ctx context.Context) error {
	settings, err := m.settings.Get(ctx)
	if err != nil {
		return err
	}
	if !settings.TunnelEnabled || strings.TrimSpace(settings.TunnelServerPublicKey) == "" || strings.TrimSpace(settings.TunnelServerEndpoint) == "" {
		return ErrInvalidServerSettings
	}
	return nil
}

func (m *Manager) BootstrapNode(ctx context.Context, nodeID uint, opts BootstrapOptions) (*BootstrapResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	settings, err := m.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(settings.TunnelServerPublicKey) == "" {
		return nil, ErrInvalidServerSettings
	}
	if strings.TrimSpace(settings.TunnelServerEndpoint) == "" {
		return nil, fmt.Errorf("%w: server endpoint not configured", ErrInvalidServerSettings)
	}

	node, err := m.nodes.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	pool, err := m.loadPool(ctx, settings)
	if err != nil {
		return nil, err
	}

	if node.TunnelRevokedAt != nil {
		return nil, ErrTunnelRevoked
	}
	if strings.TrimSpace(node.WGTunnelIP) != "" && !opts.ForceReissue {
		return nil, ErrNodeAlreadyProvisioned
	}

	var clientKeys KeyPair
	if strings.TrimSpace(opts.ClientPublicKey) != "" {
		if err := ValidatePublicKey(strings.TrimSpace(opts.ClientPublicKey)); err != nil {
			return nil, fmt.Errorf("invalid client public key: %w", err)
		}
		clientKeys = KeyPair{PublicKey: strings.TrimSpace(opts.ClientPublicKey)}
	} else {
		generated, err := GenerateKeyPair()
		if err != nil {
			return nil, err
		}
		clientKeys = generated
	}

	if err := m.ensureUniquePeerKey(ctx, clientKeys.PublicKey, node.ID, 0); err != nil {
		return nil, err
	}

	assignedIP, err := pool.Keep(node.WGTunnelIP)
	if err != nil {
		return nil, err
	}

	allowedIPs := []string{strings.TrimSpace(settings.TunnelCIDR)}
	if len(opts.ClientAllowedIPs) > 0 {
		validated, err := validateClientAllowedIPs(opts.ClientAllowedIPs, settings.TunnelCIDR, splitCSV(node.AdvertisedSubnets))
		if err != nil {
			return nil, err
		}
		allowedIPs = validated
	}

	presharedKey, err := GeneratePresharedKey()
	if err != nil {
		return nil, err
	}

	serverEndpoint := domain.TunnelEndpoint(settings)
	bundle := ClientBundle{
		PrivateKey:      clientKeys.PrivateKey,
		PublicKey:       clientKeys.PublicKey,
		Address:         assignedIP.String() + "/32",
		ServerPublicKey: settings.TunnelServerPublicKey,
		ServerEndpoint:  serverEndpoint,
		PresharedKey:    presharedKey,
		AllowedIPs:      allowedIPs,
		Keepalive:       25,
	}

	node.WGPublicKey = clientKeys.PublicKey
	node.WGPresharedKey = presharedKey
	node.WGTunnelIP = assignedIP.String()
	node.WGAllowedIPs = assignedIP.String() + "/32"
	node.WGEndpoint = serverEndpoint
	node.WGLastHandshake = nil
	node.TunnelStatus = domain.TunnelStatusProvisioned

	if err := m.nodes.Update(ctx, node); err != nil {
		pool.Release(assignedIP)
		return nil, err
	}

	if err := m.writeServerConfigLocked(ctx, settings); err != nil {
		return nil, err
	}
	_ = m.applyPeersLocked(ctx)

	return &BootstrapResult{
		Node:              node,
		ClientConfig:      RenderClientConfig(bundle),
		ClientBundle:      bundle,
		ServerPublicKey:   settings.TunnelServerPublicKey,
		ServerTunnelIP:    strings.TrimSpace(settings.TunnelServerTunnelIP),
		AdvertisedSubnets: splitCSV(node.AdvertisedSubnets),
	}, nil
}

type BootstrapOptions struct {
	ForceReissue     bool
	ClientAllowedIPs []string
	ClientPublicKey  string
}

func (m *Manager) WriteServerConfig(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	settings, err := m.settings.Get(ctx)
	if err != nil {
		return err
	}
	return m.writeServerConfigLocked(ctx, settings)
}

func (m *Manager) writeServerConfigLocked(ctx context.Context, settings *domain.AppSettings) error {
	path := strings.TrimSpace(settings.TunnelConfigPath)
	if path == "" || m.rehearsal != nil {
		return nil
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return err
	}
	peers := make([]PeerConfig, 0, len(nodes))
	for _, node := range nodes {
		if strings.TrimSpace(node.WGPublicKey) == "" || strings.TrimSpace(node.WGTunnelIP) == "" {
			continue
		}
		peers = append(peers, PeerConfig{
			Name:         fmt.Sprintf("node-%d-%s", node.ID, node.Name),
			PublicKey:    node.WGPublicKey,
			PresharedKey: strings.TrimSpace(node.WGPresharedKey),
			AllowedIPs:   []string{node.WGTunnelIP + "/32"},
			Keepalive:    25,
		})
	}
	cfg := ServerConfig{
		PrivateKey: settings.TunnelServerPrivateKey,
		Address:    settings.TunnelServerTunnelIP + cidrMask(settings.TunnelCIDR),
		ListenPort: settings.TunnelListenPort,
		MTU:        DefaultMTU,
		Peers:      peers,
	}
	rendered := RenderServerConfig(cfg)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, []byte(rendered), 0o600); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func cidrMask(cidr string) string {
	idx := strings.Index(cidr, "/")
	if idx < 0 {
		return "/32"
	}
	return cidr[idx:]
}

func (m *Manager) RevokeNode(ctx context.Context, nodeID uint) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	settings, err := m.settings.Get(ctx)
	if err != nil {
		return err
	}
	node, err := m.nodes.GetByID(ctx, nodeID)
	if err != nil {
		return err
	}
	tunnelIP := node.WGTunnelIP
	node.WGPublicKey = ""
	node.WGPresharedKey = ""
	node.WGTunnelIP = ""
	node.WGAllowedIPs = ""
	node.WGEndpoint = ""
	node.WGLastHandshake = nil
	node.TunnelStatus = domain.TunnelStatusInactive
	now := time.Now().UTC()
	node.TunnelRevokedAt = &now
	if err := m.nodes.Update(ctx, node); err != nil {
		return err
	}
	m.tellLocked(ctx, CommandRefresh, tunnelIP)
	if err := m.writeServerConfigLocked(ctx, settings); err != nil {
		return err
	}
	return m.applyPeersLocked(ctx)
}

func splitCSV(value string) []string {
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
