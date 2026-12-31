package main

import (
	"net/netip"
	"testing"
)

func TestSharedAddressIsSeenOnTheWayToTheHub(t *testing.T) {
	for name, tc := range map[string]struct {
		hops []string
		want bool
	}{
		"own address":     {[]string{"172.17.0.1", "192.168.1.1", "203.0.113.1"}, false},
		"carrier NAT":     {[]string{"192.168.1.1", "100.64.0.1", "203.0.113.1"}, true},
		"DS-Lite":         {[]string{"192.168.1.1", "192.0.0.1"}, true},
		"nobody answered": {nil, false},
	} {
		var hops []netip.Addr
		for _, hop := range tc.hops {
			hops = append(hops, netip.MustParseAddr(hop))
		}
		var address sharedAddress
		address.found.Store(crossesCarrier(hops))
		want := "/heartbeat"
		if tc.want {
			want += "?shared_address=1"
		}
		if got := address.heartbeatURL("/heartbeat"); got != want {
			t.Errorf("%s: got %s", name, got)
		}
	}
}
