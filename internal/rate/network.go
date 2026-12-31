package rate

import "net/netip"

// ClientNetwork is what a client address counts as. One IPv6 connection usually
// has a whole /64 to choose addresses from.
func ClientNetwork(host string) string {
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, 64).Masked().String()
}
