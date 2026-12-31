package domain

import (
	"net"
	"strconv"
	"strings"
)

const DefaultTunnelPort = 51820

// TunnelEndpoint is the address nodes and devices dial. The port of the
// server is added when the setting names only a host.
func TunnelEndpoint(settings *AppSettings) string {
	endpoint := strings.TrimSpace(settings.TunnelServerEndpoint)
	if endpoint == "" {
		return ""
	}
	if _, _, err := net.SplitHostPort(endpoint); err == nil {
		return endpoint
	}
	port := settings.TunnelListenPort
	if port <= 0 {
		port = DefaultTunnelPort
	}
	return net.JoinHostPort(strings.Trim(endpoint, "[]"), strconv.Itoa(port))
}

// IssuedConfig sums up the parts of a device config that only the hub can
// change. A device needs a new config once they differ.
func IssuedConfig(settings *AppSettings, tunnelIP string) string {
	parts := []string{TunnelEndpoint(settings), strings.TrimSpace(settings.TunnelServerPublicKey), strings.TrimSpace(tunnelIP)}
	if settings.TunnelDNSEnabled {
		parts = append(parts, "dns="+strings.TrimSpace(settings.TunnelServerTunnelIP))
	}
	return strings.Join(parts, " ")
}
