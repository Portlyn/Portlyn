package netguard

import (
	"net/netip"
	"testing"
)

func TestIsCloudflare(t *testing.T) {
	for raw, want := range map[string]bool{
		"104.21.3.4": true, "::ffff:172.67.1.1": true, "2606:4700:3030::1": true,
		"203.0.113.9": false, "104.28.0.1": false, "192.168.1.1": false, "2a01:4f8::1": false,
	} {
		if got := IsCloudflare(netip.MustParseAddr(raw)); got != want {
			t.Errorf("%s: %v", raw, got)
		}
	}
}
