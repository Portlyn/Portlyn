package rate

import "testing"

func TestClientNetwork(t *testing.T) {
	for host, want := range map[string]string{
		"203.0.113.5":         "203.0.113.5",
		"::ffff:203.0.113.5":  "203.0.113.5",
		"2001:db8:1:2:3::4":   "2001:db8:1:2::/64",
		"fe80::1%eth0":        "fe80::/64",
		"not-an-address":      "not-an-address",
		"":                    "",
		"2001:db8:1:2:ffff::": "2001:db8:1:2::/64",
	} {
		if got := ClientNetwork(host); got != want {
			t.Errorf("%q counts as %q, want %q", host, got, want)
		}
	}
}
