package limits

import (
	"net/netip"
	"testing"
)

type fakeNetworks map[uint]string

func (f fakeNetworks) Contains(id uint, addr netip.Addr) bool { return f[id] == addr.String() }

func TestNamedNetworksInLists(t *testing.T) {
	checker := Checker{Networks: fakeNetworks{3: "203.0.113.7"}}
	home, stranger := netip.MustParseAddr("::ffff:203.0.113.7"), netip.MustParseAddr("198.51.100.1")
	for name, tc := range map[string]struct {
		allow, block   []string
		home, stranger Reason
	}{
		"allowed":         {allow: []string{"network:3"}, stranger: NetworkNotAllowed},
		"mixed":           {allow: []string{"network:3", "198.51.100.0/24"}},
		"blocked":         {block: []string{"network:3"}, home: BlockedNetwork},
		"no such network": {allow: []string{"network:9"}, home: NetworkNotAllowed, stranger: NetworkNotAllowed},
		"cannot be read":  {allow: []string{"network:home"}, home: NetworkNotAllowed, stranger: NetworkNotAllowed},
	} {
		rules := ParseLists(tc.allow, tc.block)
		if got := checker.CheckNetworks(rules, home); got != tc.home {
			t.Errorf("%s: home got %q, want %q", name, got, tc.home)
		}
		if got := checker.CheckNetworks(rules, stranger); got != tc.stranger {
			t.Errorf("%s: stranger got %q, want %q", name, got, tc.stranger)
		}
	}
	if got := (Checker{}).CheckNetworks(ParseLists([]string{"network:3"}, nil), home); got != NetworkNotAllowed {
		t.Errorf("without a list of networks nobody may pass, got %q", got)
	}
}
