package portforward

import (
	"context"
	"net/netip"
	"slices"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

func rulesOf(item domain.PortForward) limits.Rules {
	return limits.Rules{
		Allow:            limits.ParsePrefixes(item.IPAllowlist),
		AllowOnly:        item.JoinRequired,
		Block:            limits.ParsePrefixes(item.IPBlocklist),
		AllowedCountries: item.AllowedCountries,
		BlockedCountries: item.BlockedCountries,
		BlockedASNs:      item.BlockedASNs,
	}
}

func (m *Manager) grants(ctx context.Context) (map[uint][]domain.PortGrant, error) {
	if m.opts.Grants == nil {
		return nil, nil
	}
	items, err := m.opts.Grants(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[uint][]domain.PortGrant)
	for _, item := range items {
		out[item.PortForwardID] = append(out[item.PortForwardID], item)
	}
	return out, nil
}

// currentRules needs the lock. Guests are added to the allowlist, a port
// without one is open to them anyway. The time is checked here and not only
// on sync, so nobody stays in when the database is away.
func (r *runner) currentRules() limits.Rules {
	rules := r.rules
	if len(r.grants) == 0 || (!rules.AllowOnly && len(rules.Allow) == 0) {
		return rules
	}
	now := time.Now()
	rules.Allow = slices.Clone(rules.Allow)
	for _, grant := range r.grants {
		if grant.Until == nil || now.Before(*grant.Until) {
			rules.Allow = append(rules.Allow, grant.Network)
		}
	}
	rules.AllowOnly = true
	return rules
}

func (r *runner) check(addr netip.Addr) limits.Reason {
	r.mu.Lock()
	rules := r.currentRules()
	r.mu.Unlock()
	return r.manager.opts.Limits.Check(rules, addr)
}

func (r *runner) refused(reason limits.Reason, addr netip.Addr) {
	denial := r.manager.denial(reason, addr)
	r.mu.Lock()
	r.denied++
	r.lastDenied = denial
	r.mu.Unlock()
}

// Allows tells whether an address gets through to the target.
func (m *Manager) Allows(id uint, addr netip.Addr) bool {
	m.mu.RLock()
	current := m.runners[id]
	m.mu.RUnlock()
	return current != nil && current.check(addr) == ""
}

func (m *Manager) denial(reason limits.Reason, addr netip.Addr) *Denial {
	out := &Denial{IP: addr.String(), Reason: string(reason), At: time.Now().UTC()}
	if m.opts.Limits.Places != nil {
		place := m.opts.Limits.Places.Find(addr)
		out.Country, out.ASN, out.Operator = place.Country, place.ASN, place.Operator
	}
	return out
}
