// Package forwarded reads what a proxy in front of the hub says about a request.
package forwarded

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// Peer is the other end of the connection.
func Peer(r *http.Request) (netip.Addr, bool) {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	addr, err := netip.ParseAddr(host)
	return addr, err == nil
}

// First is the value the proxy next to the visitor wrote.
func First(value string) string {
	first, _, _ := strings.Cut(value, ",")
	return strings.TrimSpace(first)
}

func Trusted(addr netip.Addr, trusted []string) bool {
	for _, raw := range trusted {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err == nil && prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// ClientIP is for requests of a trusted proxy only.
func ClientIP(header http.Header, trusted []string) (netip.Addr, bool) {
	// HAProxy adds a line of its own after the one the visitor sent.
	if addr, ok := lastUntrusted(strings.Join(header.Values("X-Forwarded-For"), ","), trusted); ok {
		return addr, true
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(header.Get("X-Real-Ip")))
	return addr, err == nil
}

func lastUntrusted(chain string, trusted []string) (netip.Addr, bool) {
	parts := strings.Split(chain, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		addr, err := parse(parts[i])
		if err != nil {
			// Everything further left was written by somebody unknown.
			return netip.Addr{}, false
		}
		if !Trusted(addr, trusted) {
			return addr, true
		}
	}
	return netip.Addr{}, false
}

// parse also reads 192.0.2.1:4711 and ::ffff:192.0.2.1, some proxies write them
// like that.
func parse(value string) (netip.Addr, error) {
	value = strings.TrimSpace(value)
	if withPort, err := netip.ParseAddrPort(value); err == nil {
		return withPort.Addr().Unmap(), nil
	}
	addr, err := netip.ParseAddr(value)
	return addr.Unmap(), err
}
