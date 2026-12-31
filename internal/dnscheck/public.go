package dnscheck

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"
)

// Hints is where the hub may learn its public address without asking anybody.
type Hints struct {
	// Fixed was entered by an admin and wins over everything else.
	Fixed []string
	// Hosts are names or addresses that should lead to the hub: the endpoint of
	// the tunnel and the address of the dashboard. A server that has a public
	// address itself knows better, after a move they still lead to the old one.
	Hosts []string
}

var carrierGrade = netip.MustParsePrefix("100.64.0.0/10")

// Public tells whether an address can be reached from the internet.
func Public(address netip.Addr) bool {
	address = address.Unmap()
	return address.IsValid() && address.IsGlobalUnicast() && !address.IsPrivate() && !carrierGrade.Contains(address)
}

// PublicAddresses returns the addresses of the hub on the internet, the one to
// use for new records first.
func (r *Resolver) PublicAddresses(ctx context.Context, hints Hints, own []netip.Addr) []netip.Addr {
	var found []netip.Addr
	add := func(items ...netip.Addr) {
		for _, item := range items {
			if item = item.Unmap(); Public(item) && !BehindCloudflare(item) && !slices.Contains(found, item) {
				found = append(found, item)
			}
		}
	}
	for _, value := range hints.Fixed {
		if address, err := netip.ParseAddr(strings.TrimSpace(value)); err == nil {
			add(address)
		}
	}
	if len(found) > 0 {
		return found
	}
	add(own...)
	if slices.ContainsFunc(found, netip.Addr.Is4) {
		return found
	}
	for _, host := range hints.Hosts {
		host = hostOf(host)
		if address, err := netip.ParseAddr(host); err == nil {
			add(address)
		} else if strings.Contains(host, ".") {
			if items, err := r.Addresses(ctx, host); err == nil {
				add(items...)
			}
		}
	}
	return found
}

// OwnAddresses reads the network interfaces.
func OwnAddresses() []netip.Addr {
	items, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, item := range items {
		if prefix, err := netip.ParsePrefix(item.String()); err == nil {
			out = append(out, prefix.Addr().Unmap())
		}
	}
	slices.SortStableFunc(out, func(a, b netip.Addr) int { return a.BitLen() - b.BitLen() })
	return out
}

// ForRecords picks what belongs into new records, at most one address of each
// kind. Machines at home have several IPv6 addresses that change, so one is only
// taken when an admin entered it or a server has exactly this one next to its
// IPv4 address.
func ForRecords(public []netip.Addr, fixed bool) []netip.Addr {
	var four, six []netip.Addr
	for _, address := range public {
		if address.Is4() {
			four = append(four, address)
		} else {
			six = append(six, address)
		}
	}
	var out []netip.Addr
	if len(four) > 0 {
		out = append(out, four[0])
	}
	if len(six) > 0 && (fixed || (len(six) == 1 && len(four) > 0)) {
		out = append(out, six[0])
	}
	return out
}

func hostOf(value string) string {
	value = strings.TrimSpace(value)
	if parsed, err := url.Parse(value); err == nil && parsed.Host != "" {
		return parsed.Hostname()
	}
	if host, _, err := net.SplitHostPort(value); err == nil {
		return host
	}
	return strings.Trim(value, "[]")
}
