package tunnel

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"

	"portlyn/internal/domain"
)

type ServerOptions struct {
	MTU       int
	LogLevel  int
	DNSServer []netip.Addr
}

type Server struct {
	mu         sync.Mutex
	options    ServerOptions
	device     *device.Device
	net        *NetStack
	started    bool
	listenPort int
	cidr       netip.Prefix
	tunnelIP   netip.Addr
	settings   *domain.AppSettings
	forwarding atomic.Pointer[[]ForwardRule]
	peers      map[string]PeerSpec
}

type ForwardRule struct {
	Sources      []netip.Prefix
	Destinations []netip.Prefix
}

func NewServer(opts ServerOptions) *Server {
	if opts.MTU <= 0 {
		opts.MTU = 1420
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

func (s *Server) Start(ctx context.Context, settings *domain.AppSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return nil
	}
	if !settings.TunnelEnabled {
		return nil
	}
	if strings.TrimSpace(settings.TunnelServerPrivateKey) == "" {
		return fmt.Errorf("tunnel: server private key missing")
	}
	tunnelIP, err := netip.ParseAddr(strings.TrimSpace(settings.TunnelServerTunnelIP))
	if err != nil {
		return fmt.Errorf("tunnel: parse server tunnel ip: %w", err)
	}
	cidr, err := netip.ParsePrefix(strings.TrimSpace(settings.TunnelCIDR))
	if err != nil {
		return fmt.Errorf("tunnel: parse cidr: %w", err)
	}
	listenPort := settings.TunnelListenPort
	if listenPort <= 0 {
		listenPort = 51820
	}

	tunDevice, netStack, err := CreateNetStack([]netip.Addr{tunnelIP}, s.options.MTU)
	if err != nil {
		return fmt.Errorf("tunnel: create tun: %w", err)
	}

	logger := device.NewLogger(s.options.LogLevel, "portlyn-wg: ")
	dev := device.NewDevice(tunDevice, conn.NewDefaultBind(), logger)
	uapi, err := keyToHex(settings.TunnelServerPrivateKey)
	if err != nil {
		dev.Close()
		return err
	}
	cfg := fmt.Sprintf("private_key=%s\nlisten_port=%d\n", uapi, listenPort)
	if err := dev.IpcSet(cfg); err != nil {
		dev.Close()
		return fmt.Errorf("tunnel: ipc set: %w", err)
	}
	if err := dev.Up(); err != nil {
		dev.Close()
		return fmt.Errorf("tunnel: bring up: %w", err)
	}
	netStack.SetInboundFilter(func(src, dst netip.Addr) bool {
		return dst == tunnelIP || s.forwardAllowed(src, dst)
	})
	if err := netStack.EnableForwarding(); err != nil {
		dev.Close()
		return fmt.Errorf("tunnel: enable forwarding: %w", err)
	}

	s.device = dev
	s.net = netStack
	s.listenPort = listenPort
	s.cidr = cidr
	s.tunnelIP = tunnelIP
	s.settings = settings
	s.peers = map[string]PeerSpec{}
	s.started = true

	go func() {
		<-ctx.Done()
		s.Stop()
	}()
	return nil
}

func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return
	}
	if s.device != nil {
		s.device.Close()
	}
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
	for hexKey := range s.peers {
		if _, keep := wanted[hexKey]; !keep {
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
	return nil
}

func (s *Server) SetForwardRules(rules []ForwardRule) {
	copied := make([]ForwardRule, len(rules))
	copy(copied, rules)
	s.forwarding.Store(&copied)
}

func (s *Server) forwardAllowed(src, dst netip.Addr) bool {
	rules := s.forwarding.Load()
	if rules == nil {
		return false
	}
	for _, rule := range *rules {
		if prefixesContain(rule.Sources, src) && prefixesContain(rule.Destinations, dst) {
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
	return s.cidr.Contains(parsed)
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
