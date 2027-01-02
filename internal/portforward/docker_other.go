//go:build !linux

package portforward

import "net/netip"

func ContainerGateway() netip.Addr { return netip.Addr{} }
