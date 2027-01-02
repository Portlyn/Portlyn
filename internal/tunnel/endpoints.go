package tunnel

import (
	"net/netip"
	"strings"
	"time"
)

// connectedFor is a little more than the time after which WireGuard makes a new
// handshake.
const connectedFor = 3 * time.Minute

// PeerEndpoints maps the public key of every connected peer to the address its
// packets come from. WireGuard only takes that from packets it could verify.
func (s *Server) PeerEndpoints() map[string]netip.Addr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started || s.device == nil {
		return nil
	}
	state, err := s.device.IpcGet()
	if err != nil {
		return nil
	}
	return connectedEndpoints(state, time.Now())
}

func connectedEndpoints(state string, now time.Time) map[string]netip.Addr {
	out := make(map[string]netip.Addr)
	var key string
	var endpoint netip.Addr
	for line := range strings.Lines(state) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch name {
		case "public_key":
			key, _ = hexToKey(value)
			endpoint = netip.Addr{}
		case "endpoint":
			if parsed, err := netip.ParseAddrPort(value); err == nil {
				endpoint = parsed.Addr()
			}
		case "last_handshake_time_sec":
			handshake := time.Unix(parseInt64(value), 0)
			if key != "" && endpoint.IsValid() && now.Sub(handshake) < connectedFor {
				out[key] = endpoint
			}
		}
	}
	return out
}
