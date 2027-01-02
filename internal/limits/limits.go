// Package limits decides whether an address may use a service or a port. The
// proxy, the port forwards and the access tester all ask here.
package limits

import (
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"

	"portlyn/internal/geoip"
)

// Reason names the limit that refused an address.
type Reason string

const (
	BlockedNetwork      Reason = "blocked_network"
	NetworkNotAllowed   Reason = "network_not_allowed"
	CrowdSec            Reason = "crowdsec"
	CrowdSecUnavailable Reason = "crowdsec_unavailable"
	BlockedCountry      Reason = "blocked_country"
	CountryNotAllowed   Reason = "country_not_allowed"
	CountryUnknown      Reason = "country_unknown"
	BlockedOperator     Reason = "blocked_operator"
	NoDatabase          Reason = "no_country_database"
)

type Rules struct {
	Allow []netip.Prefix
	// AllowOnly refuses everybody while nothing is allowed.
	AllowOnly        bool
	Block            []netip.Prefix
	AllowedCountries []string
	BlockedCountries []string
	BlockedASNs      []uint
	// AllowNamed and BlockNamed are the numbers of named networks.
	AllowNamed []uint
	BlockNamed []uint
}

// NeedDatabase is true when the rules cannot be checked without looking the
// address up.
func (r Rules) NeedDatabase() bool {
	return r.byCountry() || len(r.BlockedASNs) > 0
}

func (r Rules) byCountry() bool {
	return len(r.AllowedCountries) > 0 || len(r.BlockedCountries) > 0
}

type Places interface {
	Find(netip.Addr) geoip.Place
}

type Reputation interface {
	IsBlocked(ip net.IP) (bool, string)
	Healthy() bool
	Enabled() bool
}

// Checker holds what the limits of all services and ports have in common.
type Checker struct {
	Places           Places
	Networks         Networks
	Reputation       Reputation
	GeoIPFailOpen    bool
	CrowdSecFailOpen bool
	Logger           *slog.Logger
}

// Check returns the first limit that refuses the address, or nothing.
func (c Checker) Check(rules Rules, addr netip.Addr) Reason {
	if reason := c.CheckNetworks(rules, addr); reason != "" {
		return reason
	}
	if reason := c.CheckReputation(addr); reason != "" {
		return reason
	}
	return c.CheckPlace(rules, addr)
}

// CheckRules leaves CrowdSec out. Ports use it for connections that are open
// already, an outage must not cut those.
func (c Checker) CheckRules(rules Rules, addr netip.Addr) Reason {
	if reason := c.CheckNetworks(rules, addr); reason != "" {
		return reason
	}
	return c.CheckPlace(rules, addr)
}

func (c Checker) CheckNetworks(rules Rules, addr netip.Addr) Reason {
	if Contains(rules.Block, addr) || c.InNamed(rules.BlockNamed, addr) {
		return BlockedNetwork
	}
	if (rules.AllowOnly || len(rules.Allow)+len(rules.AllowNamed) > 0) && !Contains(rules.Allow, addr) && !c.InNamed(rules.AllowNamed, addr) {
		return NetworkNotAllowed
	}
	return ""
}

func (c Checker) CheckReputation(addr netip.Addr) Reason {
	if c.Reputation == nil || !c.Reputation.Enabled() {
		return ""
	}
	if !c.Reputation.Healthy() {
		if !c.CrowdSecFailOpen {
			c.warn("CrowdSec does not answer, refusing")
			return CrowdSecUnavailable
		}
		c.warn("CrowdSec does not answer, letting everyone pass as configured")
	}
	if blocked, _ := c.Reputation.IsBlocked(net.IP(plain(addr).AsSlice())); blocked {
		return CrowdSec
	}
	return ""
}

// CheckPlace never refuses local addresses, they are in no country.
func (c Checker) CheckPlace(rules Rules, addr netip.Addr) Reason {
	addr = plain(addr)
	if !rules.NeedDatabase() || geoip.IsLocal(addr) {
		return ""
	}
	var place geoip.Place
	if c.Places != nil {
		place = c.Places.Find(addr)
	}
	missing := rules.byCountry() && !place.HasCountries || len(rules.BlockedASNs) > 0 && !place.HasOperators
	if missing && !c.GeoIPFailOpen {
		return NoDatabase
	}
	if place.HasCountries {
		if reason := checkCountry(rules, place.Country); reason != "" {
			return reason
		}
	}
	if place.ASN != 0 && slices.Contains(rules.BlockedASNs, uint(place.ASN)) {
		return BlockedOperator
	}
	return ""
}

func checkCountry(rules Rules, country string) Reason {
	switch {
	case country == "" && len(rules.AllowedCountries) > 0:
		return CountryUnknown
	case country != "" && slices.Contains(rules.BlockedCountries, country):
		return BlockedCountry
	case len(rules.AllowedCountries) > 0 && !slices.Contains(rules.AllowedCountries, country):
		return CountryNotAllowed
	default:
		return ""
	}
}

func (c Checker) warn(message string) {
	if c.Logger != nil {
		c.Logger.Warn(message)
	}
}

// plain turns ::ffff:192.0.2.1 into 192.0.2.1 and drops the zone. Networks do
// not contain the other forms.
func plain(addr netip.Addr) netip.Addr {
	return addr.Unmap().WithZone("")
}

func Contains(prefixes []netip.Prefix, addr netip.Addr) bool {
	addr = plain(addr)
	return slices.ContainsFunc(prefixes, func(prefix netip.Prefix) bool { return prefix.Contains(addr) })
}

func ParsePrefix(value string) (netip.Prefix, bool) {
	value = strings.TrimSpace(value)
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.Masked(), true
	}
	if addr, err := netip.ParseAddr(value); err == nil {
		addr = plain(addr)
		return netip.PrefixFrom(addr, addr.BitLen()), true
	}
	return netip.Prefix{}, false
}
