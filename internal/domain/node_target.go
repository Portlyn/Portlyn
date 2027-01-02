package domain

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

const (
	serviceTunnelPortFirst = 20000
	serviceTunnelPortCount = 40000
)

// ServiceTunnelPort is the port a node opens on its tunnel address for one
// service. Using the target port instead would mix up services that point at
// the same port on different hosts.
func ServiceTunnelPort(serviceID uint) int {
	return serviceTunnelPortFirst + int(serviceID%serviceTunnelPortCount)
}

type NodeTarget struct {
	URL string
	// Host is what the upstream gets as Host header. It keeps the port of the
	// real target, so the internal tunnel port never shows up in the app.
	Host string
}

func ResolveNodeTarget(service Service, rawTarget string) (NodeTarget, bool) {
	if service.NodeID == nil || service.Node == nil {
		return NodeTarget{}, false
	}
	tunnelIP := strings.TrimSpace(service.Node.WGTunnelIP)
	parsed, err := url.Parse(strings.TrimSpace(rawTarget))
	if err != nil || parsed.Host == "" || tunnelIP == "" {
		return NodeTarget{}, false
	}
	host := tunnelIP
	if port := parsed.Port(); port != "" {
		host = net.JoinHostPort(tunnelIP, port)
	}
	port := service.tunnelPort
	if port == 0 {
		port = ServiceTunnelPort(service.ID)
	}
	parsed.Host = net.JoinHostPort(tunnelIP, strconv.Itoa(port))
	return NodeTarget{URL: parsed.String(), Host: host}, true
}
