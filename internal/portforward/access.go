package portforward

import (
	"net/netip"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

func rulesOf(item domain.PortForward) limits.Rules {
	return limits.Rules{
		Allow:            limits.ParsePrefixes(item.IPAllowlist),
		Block:            limits.ParsePrefixes(item.IPBlocklist),
		AllowedCountries: item.AllowedCountries,
		BlockedCountries: item.BlockedCountries,
		BlockedASNs:      item.BlockedASNs,
	}
}

func (m *Manager) denial(reason limits.Reason, addr netip.Addr) *Denial {
	out := &Denial{IP: addr.String(), Reason: string(reason), At: time.Now().UTC()}
	if m.opts.Limits.Places != nil {
		place := m.opts.Limits.Places.Find(addr)
		out.Country, out.ASN, out.Operator = place.Country, place.ASN, place.Operator
	}
	return out
}
