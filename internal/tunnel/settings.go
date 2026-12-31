package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	"portlyn/internal/domain"
)

// SettingError is a setting that cannot work. The start of the code names the
// setting: tunnel_address_, tunnel_port_ or tunnel_network_.
type SettingError struct {
	Code    string
	Message string
}

func (e *SettingError) Error() string { return e.Message }

type SettingsChange struct {
	Enabled        *bool
	Endpoint       *string
	ListenPort     *int
	CIDR           *string
	ServerTunnelIP *string
	ConfigPath     *string
	DNSEnabled     *bool
	DNSResolver    *string
	// DevicesPerPerson is how many devices people may add themselves, 0 turns it off.
	DevicesPerPerson *int
}

// sharedNetwork is meant for providers, some people use it for tunnels.
var sharedNetwork = netip.MustParsePrefix("100.64.0.0/10")

var hostnamePattern = regexp.MustCompile(`^[a-zA-Z0-9_]([a-zA-Z0-9_-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9_]([a-zA-Z0-9_-]{0,61}[a-zA-Z0-9])?)*\.?$`)

// UpdateSettings checks, saves and applies new settings. Connected nodes hear
// about them before the server switches over.
func (m *Manager) UpdateSettings(ctx context.Context, change SettingsChange) (*domain.AppSettings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, err := m.settings.Get(ctx)
	if err != nil {
		return nil, err
	}
	if current.TunnelListenPort == 0 {
		current.TunnelListenPort = domain.DefaultTunnelPort
	}
	next := *current
	change.applyTo(&next)
	if next.TunnelEnabled {
		if _, err := fillServerIdentity(&next); err != nil {
			return nil, err
		}
	}
	if err := validateSettings(&next); err != nil {
		return nil, err
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return nil, err
	}
	moved := next.TunnelCIDR != current.TunnelCIDR || next.TunnelServerTunnelIP != current.TunnelServerTunnelIP
	if moved {
		for _, node := range nodes {
			if err := CheckSubnets(node.AdvertisedSubnets, next.TunnelCIDR); err != nil {
				return nil, err
			}
		}
	}
	running := m.server != nil && m.server.Started()
	if next.TunnelEnabled && m.server != nil && !(running && current.TunnelListenPort == next.TunnelListenPort) {
		if err := checkPort(next.TunnelListenPort); err != nil {
			return nil, err
		}
	}
	if err := m.settings.Upsert(ctx, &next); err != nil {
		return nil, err
	}
	if moved {
		if err := m.readdressLocked(ctx, &next); err != nil {
			return nil, err
		}
	}
	if running && next.TunnelEnabled && (moved || domain.TunnelEndpoint(&next) != domain.TunnelEndpoint(current)) {
		addresses := make([]string, 0, len(nodes))
		for _, node := range nodes {
			addresses = append(addresses, node.WGTunnelIP)
		}
		m.tellLocked(ctx, CommandRefresh, addresses...)
	}
	if err := m.applyLocked(ctx, &next); err != nil {
		undoErr := errors.Join(m.settings.Upsert(ctx, current), m.readdressLocked(ctx, current), m.applyLocked(ctx, current))
		return nil, errors.Join(err, undoErr)
	}
	return &next, m.writeServerConfigLocked(ctx, &next)
}

func (change SettingsChange) applyTo(settings *domain.AppSettings) {
	if change.Enabled != nil {
		settings.TunnelEnabled = *change.Enabled
	}
	if change.Endpoint != nil {
		settings.TunnelServerEndpoint = strings.TrimSpace(*change.Endpoint)
	}
	if change.ListenPort != nil {
		settings.TunnelListenPort = *change.ListenPort
	}
	if change.CIDR != nil {
		settings.TunnelCIDR = strings.TrimSpace(*change.CIDR)
		if prefix, err := netip.ParsePrefix(settings.TunnelCIDR); err == nil {
			settings.TunnelCIDR = prefix.Masked().String()
			if ip, err := netip.ParseAddr(settings.TunnelServerTunnelIP); err != nil || !prefix.Contains(ip) {
				settings.TunnelServerTunnelIP = prefix.Masked().Addr().Next().String()
			}
		}
	}
	if change.ServerTunnelIP != nil {
		settings.TunnelServerTunnelIP = strings.TrimSpace(*change.ServerTunnelIP)
	}
	if change.ConfigPath != nil {
		settings.TunnelConfigPath = strings.TrimSpace(*change.ConfigPath)
	}
	if change.DNSEnabled != nil {
		settings.TunnelDNSEnabled = *change.DNSEnabled
	}
	if change.DNSResolver != nil {
		settings.TunnelDNSResolver = strings.TrimSpace(*change.DNSResolver)
	}
	if change.DevicesPerPerson != nil {
		settings.DevicesPerPerson = *change.DevicesPerPerson
	}
}

func validateSettings(settings *domain.AppSettings) error {
	if settings.TunnelServerEndpoint == "" {
		if settings.TunnelEnabled {
			return &SettingError{"tunnel_address_missing", "the public address is missing"}
		}
	} else if _, _, err := SplitEndpoint(settings.TunnelServerEndpoint); err != nil {
		return err
	}
	if settings.TunnelListenPort < 1 || settings.TunnelListenPort > 65535 {
		return &SettingError{"tunnel_port_invalid", "the UDP port must be between 1 and 65535"}
	}
	network, err := netip.ParsePrefix(settings.TunnelCIDR)
	if err != nil || !network.Addr().Is4() || !(network.Addr().IsPrivate() || sharedNetwork.Contains(network.Addr())) || network.Bits() < 8 || network.Bits() > 29 {
		return &SettingError{"tunnel_network_invalid", "the network must be a private one such as 10.42.0.0/16"}
	}
	ip, err := netip.ParseAddr(settings.TunnelServerTunnelIP)
	if err != nil || !network.Contains(ip) || ip == network.Masked().Addr() || !network.Contains(ip.Next()) {
		return &SettingError{"tunnel_network_server", "the address of this server must lie in the network of the tunnel"}
	}
	if settings.TunnelDNSResolver == "" {
		return nil
	}
	resolver, err := ResolverAddress(settings.TunnelDNSResolver)
	if err != nil {
		return err
	}
	if resolver.Addr() == ip {
		return &SettingError{"tunnel_dns_invalid", "the DNS server must not be this server itself"}
	}
	return nil
}

// CheckSubnets refuses networks of a node that lie inside the tunnel.
func CheckSubnets(subnets, tunnelCIDR string) error {
	network, err := netip.ParsePrefix(strings.TrimSpace(tunnelCIDR))
	if err != nil {
		return nil
	}
	for _, subnet := range parsePrefixes(splitCSV(subnets)) {
		if covered(subnet, []netip.Prefix{network}) {
			return &SettingError{"tunnel_network_overlap", fmt.Sprintf("%s is part of the tunnel network %s", subnet, network)}
		}
	}
	return nil
}

// SplitEndpoint takes a public address apart. The port is 0 if it names none.
func SplitEndpoint(endpoint string) (host string, port int, err error) {
	invalid := &SettingError{"tunnel_address_invalid", "the public address must look like vpn.example.com or vpn.example.com:51820"}
	host = strings.TrimSpace(endpoint)
	if name, rawPort, splitErr := net.SplitHostPort(host); splitErr == nil {
		host = name
		if port, err = strconv.Atoi(rawPort); err != nil || port < 1 || port > 65535 {
			return "", 0, invalid
		}
	}
	host = strings.Trim(host, "[]")
	if addr, addrErr := netip.ParseAddr(host); addrErr == nil {
		if addr.IsUnspecified() || addr.IsMulticast() {
			return "", 0, invalid
		}
		return host, port, nil
	}
	if len(host) > 253 || !hostnamePattern.MatchString(host) {
		return "", 0, invalid
	}
	return host, port, nil
}

func portInUse(port int) *SettingError {
	return &SettingError{"tunnel_port_in_use", fmt.Sprintf("UDP port %d on this server is already in use", port)}
}

func checkPort(port int) error {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: port})
	if errors.Is(err, syscall.EADDRINUSE) {
		return portInUse(port)
	}
	if err == nil {
		_ = conn.Close()
	}
	return nil
}

// Sync brings the running server in line with the database. Another hub may
// have changed it, and a port that was taken may be free by now.
func (m *Manager) Sync(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	settings, err := m.settings.Get(ctx)
	if err != nil {
		return err
	}
	if settings.TunnelEnabled {
		if settings, err = m.ensureServerKeyLocked(ctx); err != nil {
			return err
		}
	}
	return m.applyLocked(ctx, settings)
}

// StartError tells why the server is not running although it should.
func (m *Manager) StartError() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startErr
}

func (m *Manager) applyLocked(ctx context.Context, settings *domain.AppSettings) error {
	if m.server == nil {
		return nil
	}
	if m.startErr = m.server.Apply(settings); m.startErr != nil {
		return m.startErr
	}
	return m.applyPeersLocked(ctx)
}

// readdressLocked moves nodes and devices into the network of the tunnel.
// Nodes learn their new address themselves, devices need a new config.
func (m *Manager) readdressLocked(ctx context.Context, settings *domain.AppSettings) error {
	pool, err := m.loadPool(ctx, settings)
	if err != nil {
		return err
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return err
	}
	for i := range nodes {
		node := &nodes[i]
		if node.WGTunnelIP == "" || pool.Fits(node.WGTunnelIP) {
			continue
		}
		address, err := pool.Allocate()
		if err != nil {
			return err
		}
		node.WGTunnelIP, node.WGAllowedIPs = address.String(), address.String()+"/32"
		if err := m.nodes.Update(ctx, node); err != nil {
			return err
		}
	}
	if m.clients == nil {
		return nil
	}
	clients, err := m.clients.List(ctx)
	if err != nil {
		return err
	}
	for i := range clients {
		client := &clients[i]
		if client.WGTunnelIP == "" || pool.Fits(client.WGTunnelIP) {
			continue
		}
		address, err := pool.Allocate()
		if err != nil {
			return err
		}
		client.WGTunnelIP = address.String()
		if err := m.clients.Update(ctx, client); err != nil {
			return err
		}
	}
	return nil
}

// ResolverAddress reads the address of a DNS server, with or without a port.
func ResolverAddress(value string) (netip.AddrPort, error) {
	value = strings.TrimSpace(value)
	address, err := netip.ParseAddrPort(value)
	if err != nil {
		var addr netip.Addr
		if addr, err = netip.ParseAddr(strings.Trim(value, "[]")); err == nil {
			address = netip.AddrPortFrom(addr, 53)
		}
	}
	if err != nil || address.Port() == 0 || address.Addr().IsUnspecified() || address.Addr().IsMulticast() {
		return netip.AddrPort{}, &SettingError{"tunnel_dns_invalid", "the DNS server must be an address such as 192.168.1.53"}
	}
	return address, nil
}
