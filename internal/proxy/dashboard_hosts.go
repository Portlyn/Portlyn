package proxy

import (
	"net/http"
	"net/netip"
	"slices"
)

// StaticPages adds the security headers of the dashboard to its files.
func StaticPages(pages http.Handler, scriptHashes func(address string) []string) http.Handler {
	return withStaticSecurityHeaders(pages, scriptHashes)
}

// SetDashboardHosts replaces the hosts that the dashboard answers on.
func (m *Manager) SetDashboardHosts(hosts ...string) {
	set := make([]string, 0, len(hosts))
	for _, host := range hosts {
		if addr, err := netip.ParseAddr(host); err == nil && addr.Is6() {
			host = "[" + host + "]"
		}
		if host = normalizeHost(host); host != "" {
			set = append(set, host)
		}
	}
	m.dashboardHosts.Store(&set)
}

func (m *Manager) isDashboardHost(host string) bool {
	if set := m.dashboardHosts.Load(); set != nil {
		return slices.Contains(*set, host)
	}
	return m.adminHost != "" && host == m.adminHost
}
