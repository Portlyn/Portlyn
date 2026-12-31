package tunnel

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"

	"portlyn/internal/domain"
)

type ServerOptions struct {
	MTU      int
	LogLevel int
}

type Server struct {
	mu         sync.Mutex
	options    ServerOptions
	device     *device.Device
	net        *NetStack
	started    bool
	config     serverConfig
	forwarding atomic.Pointer[[]ForwardRule]
	peers      map[string]PeerSpec
	services   HubServices
	listeners  []io.Closer
}

type serverConfig struct {
	keyHex string
	port   int
	cidr   netip.Prefix
	ip     netip.Addr
}

func NewServer(opts ServerOptions) *Server {
	if opts.MTU <= 0 {
		opts.MTU = DefaultMTU
	}
	if opts.LogLevel == 0 {
		opts.LogLevel = device.LogLevelError
	}
	return &Server{options: opts}
}

func (s *Server) Started() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started
}

func parseServerConfig(settings *domain.AppSettings) (serverConfig, error) {
	var cfg serverConfig
	if strings.TrimSpace(settings.TunnelServerPrivateKey) == "" {
		return cfg, fmt.Errorf("tunnel: server private key missing")
	}
	var err error
	if cfg.keyHex, err = keyToHex(settings.TunnelServerPrivateKey); err != nil {
		return cfg, err
	}
	if cfg.ip, err = netip.ParseAddr(strings.TrimSpace(settings.TunnelServerTunnelIP)); err != nil {
		return cfg, fmt.Errorf("tunnel: parse server tunnel ip: %w", err)
	}
	if cfg.cidr, err = netip.ParsePrefix(strings.TrimSpace(settings.TunnelCIDR)); err != nil {
		return cfg, fmt.Errorf("tunnel: parse cidr: %w", err)
	}
	if cfg.port = settings.TunnelListenPort; cfg.port <= 0 {
		cfg.port = domain.DefaultTunnelPort
	}
	return cfg, nil
}

// Apply starts, restarts or stops the server so that it matches the settings.
// It leaves a running server alone when nothing it depends on has changed, and
// returns to the previous state when the new one does not work.
func (s *Server) Apply(settings *domain.AppSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !settings.TunnelEnabled {
		s.stopLocked()
		return nil
	}
	cfg, err := parseServerConfig(settings)
	if err != nil {
		return err
	}
	if s.started && cfg == s.config {
		return nil
	}
	previous, running := s.config, s.started
	if running && cfg.port != previous.port {
		if err := checkPort(cfg.port); err != nil {
			return err
		}
	}
	s.stopLocked()
	if err := s.startLocked(cfg); err != nil {
		if running {
			return errors.Join(err, s.startLocked(previous))
		}
		return err
	}
	return nil
}

func (s *Server) startLocked(cfg serverConfig) error {
	tunDevice, netStack, err := CreateNetStack([]netip.Addr{cfg.ip}, s.options.MTU)
	if err != nil {
		return fmt.Errorf("tunnel: create tun: %w", err)
	}
	dev := device.NewDevice(tunDevice, conn.NewDefaultBind(), device.NewLogger(s.options.LogLevel, "portlyn-wg: "))
	err = dev.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=%d\n", cfg.keyHex, cfg.port))
	if err == nil {
		err = dev.Up()
	}
	if err != nil {
		dev.Close()
		if errors.Is(err, syscall.EADDRINUSE) {
			return portInUse(cfg.port)
		}
		return fmt.Errorf("tunnel: start: %w", err)
	}
	netStack.SetInboundFilter(func(flow Flow) bool {
		return flow.Dst == cfg.ip || s.forwardAllowed(flow)
	})
	netStack.EnableForwarding()

	s.device = dev
	s.net = netStack
	s.config = cfg
	s.peers = map[string]PeerSpec{}
	s.started = true
	if err := s.openListenersLocked(); err != nil {
		s.stopLocked()
		return err
	}
	return nil
}

func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *Server) stopLocked() {
	if !s.started {
		return
	}
	s.closeListenersLocked()
	s.device.Close()
	s.device = nil
	s.net = nil
	s.started = false
}

type PeerSpec struct {
	PublicKey    string
	PresharedKey string
	AllowedIPs   []string
}

func (s *Server) ApplyPeers(peers []domain.Node) error {
	specs := make([]PeerSpec, 0, len(peers))
	for _, peer := range peers {
		ip := strings.TrimSpace(peer.WGTunnelIP)
		if strings.TrimSpace(peer.WGPublicKey) == "" || ip == "" {
			continue
		}
		specs = append(specs, PeerSpec{PublicKey: peer.WGPublicKey, AllowedIPs: []string{ip + "/32"}})
	}
	return s.ApplyPeerSpecs(specs)
}

// ApplyPeerSpecs only touches peers that changed. Configuring a peer anew would
// end its session and cut every connection through it.
func (s *Server) ApplyPeerSpecs(specs []PeerSpec) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started || s.device == nil {
		return nil
	}
	wanted := make(map[string]PeerSpec, len(specs))
	for _, spec := range specs {
		if strings.TrimSpace(spec.PublicKey) == "" || len(spec.AllowedIPs) == 0 {
			continue
		}
		hexKey, err := keyToHex(strings.TrimSpace(spec.PublicKey))
		if err != nil {
			return err
		}
		wanted[hexKey] = spec
	}

	var b strings.Builder
	var gone []netip.Addr
	for hexKey, spec := range s.peers {
		if _, keep := wanted[hexKey]; !keep {
			gone = append(gone, hostsOf(spec.AllowedIPs)...)
			fmt.Fprintf(&b, "public_key=%s\nremove=true\n", hexKey)
		}
	}
	for hexKey, spec := range wanted {
		current, known := s.peers[hexKey]
		if known && current.PresharedKey == spec.PresharedKey && slices.Equal(current.AllowedIPs, spec.AllowedIPs) {
			continue
		}
		fmt.Fprintf(&b, "public_key=%s\n", hexKey)
		psk := strings.TrimSpace(spec.PresharedKey)
		if psk != "" || known {
			pskHex := strings.Repeat("0", 64)
			if psk != "" {
				var err error
				if pskHex, err = keyToHex(psk); err != nil {
					return err
				}
			}
			fmt.Fprintf(&b, "preshared_key=%s\n", pskHex)
		}
		b.WriteString("replace_allowed_ips=true\n")
		for _, cidr := range spec.AllowedIPs {
			if cidr = strings.TrimSpace(cidr); cidr != "" {
				fmt.Fprintf(&b, "allowed_ip=%s\n", cidr)
			}
		}
		b.WriteString("persistent_keepalive_interval=25\n")
	}
	if b.Len() == 0 {
		return nil
	}
	if err := s.device.IpcSet(b.String()); err != nil {
		s.peers = map[string]PeerSpec{}
		return errors.Join(err, s.device.IpcSet("replace_peers=true\n"))
	}
	s.peers = wanted
	if len(gone) > 0 {
		s.net.dropConnections(gone)
	}
	return nil
}

func hostsOf(networks []string) []netip.Addr {
	var hosts []netip.Addr
	for _, prefix := range parsePrefixes(networks) {
		if prefix.IsSingleIP() {
			hosts = append(hosts, prefix.Addr())
		}
	}
	return hosts
}

func (s *Server) SetForwardRules(rules []ForwardRule) {
	copied := make([]ForwardRule, len(rules))
	copy(copied, rules)
	s.forwarding.Store(&copied)
}

func (s *Server) forwardAllowed(flow Flow) bool {
	rules := s.forwarding.Load()
	if rules == nil {
		return false
	}
	for _, rule := range *rules {
		if rule.allows(flow) {
			return true
		}
	}
	return false
}

func prefixesContain(prefixes []netip.Prefix, addr netip.Addr) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func (s *Server) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	s.mu.Lock()
	stack := s.net
	started := s.started
	s.mu.Unlock()
	if !started || stack == nil {
		return nil, fmt.Errorf("tunnel: server not running")
	}
	return stack.DialContext(ctx, network, address)
}

func (s *Server) ContainsTunnelIP(addr string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return false
	}
	parsed, err := netip.ParseAddr(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	return s.config.cidr.Contains(parsed)
}

func (s *Server) PeerHandshakes() map[string]time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]time.Time)
	if !s.started || s.device == nil {
		return out
	}
	value, err := s.device.IpcGet()
	if err != nil {
		return out
	}
	var currentKey string
	for _, line := range strings.Split(value, "\n") {
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		switch parts[0] {
		case "public_key":
			currentKey = parts[1]
		case "last_handshake_time_sec":
			secs := parseInt64(parts[1])
			if secs > 0 && currentKey != "" {
				if pub, err := hexToKey(currentKey); err == nil {
					out[pub] = time.Unix(secs, 0).UTC()
				}
			}
		}
	}
	return out
}

func keyToHex(value string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return "", fmt.Errorf("decode key: %w", err)
	}
	if len(decoded) != 32 {
		return "", fmt.Errorf("invalid key length: %d", len(decoded))
	}
	return hex.EncodeToString(decoded), nil
}

func hexToKey(value string) (string, error) {
	decoded, err := hex.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return "", err
	}
	if len(decoded) != 32 {
		return "", fmt.Errorf("invalid hex key length: %d", len(decoded))
	}
	return base64.StdEncoding.EncodeToString(decoded), nil
}

func parseInt64(value string) int64 {
	var out int64
	for _, c := range strings.TrimSpace(value) {
		if c < '0' || c > '9' {
			return 0
		}
		out = out*10 + int64(c-'0')
	}
	return out
}
