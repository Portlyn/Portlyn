package limits

import (
	"net"
	"net/netip"
	"testing"

	"portlyn/internal/geoip"
)

type places map[string]geoip.Place

func (p places) Find(addr netip.Addr) geoip.Place {
	place := p[addr.String()]
	place.HasCountries, place.HasOperators = p != nil, p != nil
	return place
}

type reputation struct{ down, listed bool }

func (r reputation) Enabled() bool                   { return true }
func (r reputation) Healthy() bool                   { return !r.down }
func (r reputation) IsBlocked(net.IP) (bool, string) { return r.listed, "ban" }

func TestCheck(t *testing.T) {
	known := places{
		"203.0.113.5": {Country: "FR", ASN: 64500, Operator: "Example Net"},
		"2001:db8::5": {Country: "DE", ASN: 3320},
	}
	networks := func(values ...string) []netip.Prefix { return ParseLists(values, nil).Allow }
	onlyDE := Rules{AllowedCountries: []string{"DE"}}
	noFR := Rules{BlockedCountries: []string{"FR"}}
	noExample := Rules{BlockedASNs: []uint{64500}}
	for name, tc := range map[string]struct {
		checker Checker
		rules   Rules
		addr    string
		want    Reason
	}{
		"no rules":                      {Checker{}, Rules{}, "203.0.113.5", ""},
		"blocked network":               {Checker{}, Rules{Block: networks("203.0.113.0/24")}, "203.0.113.5", BlockedNetwork},
		"blocked address, mapped":       {Checker{}, Rules{Block: networks("203.0.113.5")}, "::ffff:203.0.113.5", BlockedNetwork},
		"blocked network, with zone":    {Checker{}, Rules{Block: networks("fe80::/10")}, "fe80::1%eth0", BlockedNetwork},
		"block beats allow":             {Checker{}, Rules{Allow: networks("203.0.113.0/24"), Block: networks("203.0.113.5")}, "203.0.113.5", BlockedNetwork},
		"not allowed":                   {Checker{}, Rules{Allow: networks("192.0.2.0/24")}, "203.0.113.5", NetworkNotAllowed},
		"allowed network":               {Checker{}, Rules{Allow: networks("203.0.113.0/24")}, "203.0.113.5", ""},
		"allowed country":               {Checker{Places: known}, onlyDE, "2001:db8::5", ""},
		"other country":                 {Checker{Places: known}, onlyDE, "203.0.113.5", CountryNotAllowed},
		"blocked country":               {Checker{Places: known}, noFR, "203.0.113.5", BlockedCountry},
		"block beats allow for country": {Checker{Places: known}, Rules{AllowedCountries: []string{"FR"}, BlockedCountries: []string{"FR"}}, "203.0.113.5", BlockedCountry},
		"unknown with allow list":       {Checker{Places: known}, onlyDE, "198.51.100.1", CountryUnknown},
		"unknown with block list":       {Checker{Places: known}, noFR, "198.51.100.1", ""},
		"local with allow list":         {Checker{Places: known}, onlyDE, "192.168.1.5", ""},
		"tunnel with allow list":        {Checker{Places: known}, onlyDE, "10.42.0.7", ""},
		"local without database":        {Checker{}, onlyDE, "192.168.1.5", ""},
		"blocked operator":              {Checker{Places: known}, noExample, "203.0.113.5", BlockedOperator},
		"other operator":                {Checker{Places: known}, noExample, "2001:db8::5", ""},
		"unknown operator":              {Checker{Places: known}, noExample, "198.51.100.1", ""},
		"country without database":      {Checker{}, noFR, "203.0.113.5", NoDatabase},
		"operator without database":     {Checker{Places: places(nil)}, noExample, "203.0.113.5", NoDatabase},
		"no database, fail open":        {Checker{GeoIPFailOpen: true}, onlyDE, "203.0.113.5", ""},
		"listed by crowdsec":            {Checker{Reputation: reputation{listed: true}}, Rules{}, "203.0.113.5", CrowdSec},
		"crowdsec down":                 {Checker{Reputation: reputation{down: true}}, Rules{}, "203.0.113.5", CrowdSecUnavailable},
		"crowdsec down, fail open":      {Checker{Reputation: reputation{down: true}, CrowdSecFailOpen: true}, Rules{}, "203.0.113.5", ""},
		"crowdsec before country":       {Checker{Places: known, Reputation: reputation{listed: true}}, onlyDE, "203.0.113.5", CrowdSec},
	} {
		if got := tc.checker.Check(tc.rules, netip.MustParseAddr(tc.addr)); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

func TestOpenConnectionsSurviveAnOutageOfCrowdSec(t *testing.T) {
	checker := Checker{Reputation: reputation{down: true}}
	if got := checker.CheckRules(Rules{}, netip.MustParseAddr("203.0.113.5")); got != "" {
		t.Fatalf("got %q", got)
	}
}
