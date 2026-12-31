//go:build !linux

package main

import "net/netip"

func firstHops(netip.AddrPort, int) []netip.Addr { return nil }
