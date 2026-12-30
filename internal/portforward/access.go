package portforward

import (
	"net"
	"net/netip"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
)

type CountryLookup interface {
	CountryISO(ip net.IP) string
	Available() bool
}

type Reputation interface {
	IsBlocked(ip net.IP) (bool, string)
	Healthy() bool
	Enabled() bool
}

type accessRules struct {
	allow            []netip.Prefix
	block            []netip.Prefix
	allowedCountries []string
	blockedCountries []string
}

func newAccessRules(item domain.PortForward) *accessRules {
	return &accessRules{
		allow:            ParsePrefixes(item.IPAllowlist),
		block:            ParsePrefixes(item.IPBlocklist),
		allowedCountries: item.AllowedCountries,
		blockedCountries: item.BlockedCountries,
	}
}

func ParsePrefix(value string) (netip.Prefix, bool) {
	value = strings.TrimSpace(value)
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.Masked(), true
	}
	if addr, err := netip.ParseAddr(value); err == nil {
		addr = addr.Unmap()
		return netip.PrefixFrom(addr, addr.BitLen()), true
	}
	return netip.Prefix{}, false
}

func ParsePrefixes(values []string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		if prefix, ok := ParsePrefix(value); ok {
			out = append(out, prefix)
		}
	}
	return out
}

func contains(prefixes []netip.Prefix, addr netip.Addr) bool {
	for _, prefix := range prefixes {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func (m *Manager) checkRules(rules *accessRules, addr netip.Addr) string {
	if contains(rules.block, addr) {
		return "blocked ip"
	}
	if len(rules.allow) > 0 && !contains(rules.allow, addr) {
		return "ip not allowed"
	}
	if len(rules.allowedCountries) == 0 && len(rules.blockedCountries) == 0 {
		return ""
	}
	if m.opts.Countries == nil || !m.opts.Countries.Available() {
		if m.opts.GeoIPFailOpen {
			return ""
		}
		return "geoip database not loaded"
	}
	country := m.opts.Countries.CountryISO(net.IP(addr.AsSlice()))
	if ok, _ := geoip.CountryAllowed(country, rules.allowedCountries, rules.blockedCountries); !ok {
		return "country " + country
	}
	return ""
}

func (m *Manager) checkReputation(addr netip.Addr) string {
	reputation := m.opts.Reputation
	if reputation == nil || !reputation.Enabled() {
		return ""
	}
	if !reputation.Healthy() && !m.opts.CrowdSecFailOpen {
		return "crowdsec unavailable"
	}
	if blocked, _ := reputation.IsBlocked(net.IP(addr.AsSlice())); blocked {
		return "crowdsec"
	}
	return ""
}
