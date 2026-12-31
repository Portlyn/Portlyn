package tunnel

import (
	"fmt"
	"net"
	"net/netip"
	"slices"
)

// HubServices answer on the address of the hub inside the tunnel. They are
// started again with every restart of the server, until their listener closes.
type HubServices struct {
	TCP map[int]func(net.Listener)
	UDP map[int]func(net.PacketConn)
}

func (s *Server) Offer(services HubServices) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closeListenersLocked()
	s.services = services
	if !s.started {
		return nil
	}
	return s.openListenersLocked()
}

func (s *Server) openListenersLocked() error {
	for port, serve := range s.services.TCP {
		listener, err := s.net.ListenTCP(port)
		if err != nil {
			return fmt.Errorf("tunnel: listen on tcp port %d: %w", port, err)
		}
		s.listeners = append(s.listeners, listener)
		go serve(listener)
	}
	for port, serve := range s.services.UDP {
		conn, err := s.net.ListenUDP(port)
		if err != nil {
			return fmt.Errorf("tunnel: listen on udp port %d: %w", port, err)
		}
		s.listeners = append(s.listeners, conn)
		go serve(conn)
	}
	return nil
}

func (s *Server) closeListenersLocked() {
	for _, listener := range s.listeners {
		_ = listener.Close()
	}
	s.listeners = nil
}

// PeerAt returns the public key of the peer that owns exactly this address.
// WireGuard drops packets of a peer that come from any other address.
func (s *Server) PeerAt(addr netip.Addr) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started || !addr.IsValid() {
		return "", false
	}
	own := netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()).String()
	key := ""
	for _, spec := range s.peers {
		if !slices.Contains(spec.AllowedIPs, own) {
			continue
		}
		// Two hubs can give out the same address at the same moment. Then
		// nobody knows which of the two peers sent the packet.
		if key != "" {
			return "", false
		}
		key = spec.PublicKey
	}
	return key, key != ""
}

// Reaches tells whether an address belongs to a peer or a network behind one.
func (s *Server) Reaches(addr netip.Addr) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return false
	}
	for _, spec := range s.peers {
		if prefixesContain(parsePrefixes(spec.AllowedIPs), addr) {
			return true
		}
	}
	return false
}
