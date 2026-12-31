package domain

import "testing"

func TestPublicHost(t *testing.T) {
	cases := map[string]bool{
		"example.com":              true,
		"photos.example.com":       true,
		"*.example.com":            true,
		"Home.Example.ORG.":        true,
		"localhost.example.com":    true,
		"localhost":                false,
		"app.localhost":            false,
		"nas":                      false,
		"nas.local":                false,
		"nas.lan":                  false,
		"nas.home.arpa":            false,
		"nas.fritz.box":            false,
		"nas.internal":             false,
		"nas.test":                 false,
		"nas.example":              false,
		"*.lan":                    false,
		"192.168.1.4":              false,
		"203.0.113.9":              false,
		"2001:db8::1":              false,
		"":                         false,
		"4.3.2.1.in-addr.arpa":     false,
		"planet.earth.example.com": true,
	}
	for host, want := range cases {
		if got := PublicHost(host); got != want {
			t.Errorf("PublicHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestDomainOfPrefersTheLongestName(t *testing.T) {
	domains := []Domain{{ID: 1, Name: "example.com"}, {ID: 2, Name: "home.example.com"}, {ID: 3, Name: "ample.com"}}
	for host, want := range map[string]uint{
		"example.com":              1,
		"*.example.com":            1,
		"nas.home.example.com":     2,
		"*.home.example.com":       2,
		"photos.example.com":       1,
		"something.else.ample.com": 3,
	} {
		got := DomainOf(host, domains)
		if got == nil || got.ID != want {
			t.Errorf("DomainOf(%q) = %v, want %d", host, got, want)
		}
	}
	if got := DomainOf("other.org", domains); got != nil {
		t.Errorf("an unknown host belongs to %v", got)
	}
}
