package main

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync/atomic"
	"time"
)

const (
	sharedAddressInterval = time.Hour
	sharedAddressHops     = 5
)

// Routers with these addresses belong to a provider that puts several customers
// behind one address: carrier-grade NAT and DS-Lite.
var carrierNetworks = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/29")}

// sharedAddress tells the hub that strangers may have the same IPv4 address as
// this node.
type sharedAddress struct {
	found atomic.Bool
}

func (s *sharedAddress) watch(ctx context.Context, hub string) {
	ticker := time.NewTicker(sharedAddressInterval)
	defer ticker.Stop()
	for {
		if target, ok := resolveIPv4(ctx, hub); ok {
			s.found.Store(crossesCarrier(firstHops(target, sharedAddressHops)))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// heartbeatURL carries the finding as a query, which older hubs ignore. They
// refuse unknown fields in the body.
func (s *sharedAddress) heartbeatURL(endpoint string) string {
	if s.found.Load() {
		return endpoint + "?shared_address=1"
	}
	return endpoint
}

func crossesCarrier(hops []netip.Addr) bool {
	return slices.ContainsFunc(hops, func(hop netip.Addr) bool {
		return slices.ContainsFunc(carrierNetworks, func(network netip.Prefix) bool { return network.Contains(hop) })
	})
}

func resolveIPv4(ctx context.Context, address string) (netip.AddrPort, bool) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return netip.AddrPort{}, false
	}
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, false
	}
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(found) == 0 || found[0].Unmap().IsPrivate() || found[0].Unmap().IsLoopback() {
		return netip.AddrPort{}, false
	}
	return netip.AddrPortFrom(found[0].Unmap(), uint16(number)), true
}
