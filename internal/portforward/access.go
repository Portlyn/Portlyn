package portforward

import (
	"net/netip"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

func rulesOf(item domain.PortForward) limits.Rules {
	rules := limits.ParseLists(item.IPAllowlist, item.IPBlocklist)
	rules.AllowedCountries = item.AllowedCountries
	rules.BlockedCountries = item.BlockedCountries
	rules.BlockedASNs = item.BlockedASNs
	return rules
}

func (m *Manager) denial(reason limits.Reason, addr netip.Addr) *Denial {
	out := &Denial{IP: addr.String(), Reason: string(reason), At: time.Now().UTC()}
	if m.opts.Limits.Places != nil {
		place := m.opts.Limits.Places.Find(addr)
		out.Country, out.ASN, out.Operator = place.Country, place.ASN, place.Operator
	}
	return out
}
