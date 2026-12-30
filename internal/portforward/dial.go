package portforward

import (
	"net"
	"net/netip"
	"strconv"
	"syscall"

	"portlyn/internal/netguard"
)

type BlockedTargetError struct {
	Reason string
}

func (e *BlockedTargetError) Error() string { return e.Reason }

// LocalDialer refuses Portlyn's own TCP ports. A raw forward to them would
// arrive from this host, which the proxy trusts to name the client IP.
func LocalDialer(blockPrivate bool, ownPorts map[int]struct{}) DialFunc {
	dialer := &net.Dialer{
		Control: func(network, address string, _ syscall.RawConn) error {
			host, rawPort, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return err
			}
			addr = addr.Unmap().WithZone("")
			if netguard.IsBlockedAddr(addr) || (blockPrivate && netguard.IsBlockedAddrStrict(addr)) {
				return &BlockedTargetError{Reason: "target address is blocked"}
			}
			port, err := strconv.Atoi(rawPort)
			if err != nil {
				return err
			}
			if _, own := ownPorts[port]; own && network[:3] == "tcp" && isThisHost(addr) {
				return &BlockedTargetError{Reason: "target is one of Portlyn's own ports"}
			}
			return nil
		},
	}
	return dialer.DialContext
}

func isThisHost(addr netip.Addr) bool {
	if addr.IsLoopback() || addr.IsUnspecified() {
		return true
	}
	local, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, item := range local {
		if prefix, err := netip.ParsePrefix(item.String()); err == nil && prefix.Addr().Unmap() == addr {
			return true
		}
	}
	return false
}
