package http

import (
	"context"
	stdhttp "net/http"
	"strings"
	"sync/atomic"
	"time"

	"portlyn/internal/domain"
)

const dashboardAddressInterval = 10 * time.Second

// dashboardAddress is what the settings say, the hub follows it without a restart.
type dashboardAddress struct {
	url       atomic.Pointer[string]
	temporary atomic.Pointer[string]
}

func (s *Server) dashboardURL() string {
	if current := s.dashboard.url.Load(); current != nil {
		return *current
	}
	return strings.TrimSpace(s.cfg.FrontendBaseURL)
}

// addressInSettings is false when FRONTEND_BASE_URL fixes the address.
func (s *Server) addressInSettings() bool {
	return s.cfg.FrontendBaseURLDefault && !s.cfg.AllowInsecureDevMode
}

// FollowDashboardAddress also notices what another hub on the same database changed.
func (s *Server) FollowDashboardAddress(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(dashboardAddressInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.ApplyDashboardAddress(ctx)
			}
		}
	}()
}

// ApplyDashboardAddress tells the proxy and the passkeys where the dashboard is.
func (s *Server) ApplyDashboardAddress(ctx context.Context) {
	settings, err := s.appSettings.Get(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("reading the address of the dashboard failed", "error", err)
		}
		return
	}
	temporary := settings.DashboardTemporaryHost
	s.dashboard.temporary.Store(&temporary)
	hosts := []string{temporary}
	if s.addressInSettings() {
		address := strings.TrimRight(strings.TrimSpace(settings.FrontendBaseURL), "/")
		if normalizeBridgeHost(address) != "" && address != s.dashboardURL() {
			s.dashboard.url.Store(&address)
			if s.webauthn != nil {
				s.webauthn.Configure("Portlyn", address)
			}
		}
		// A tunnel over SSH has to work when the name does not.
		hosts = append(hosts, "localhost")
	}
	if s.proxy != nil {
		s.proxy.SetDashboardHosts(append(hosts, normalizeBridgeHost(s.dashboardURL()))...)
	}
}

// moveDashboard keeps the address in use open until somebody signed in at the
// new one, a typing mistake must not lock anybody out.
func (s *Server) moveDashboard(r *stdhttp.Request, item *domain.AppSettings, address string) {
	before, after := normalizeBridgeHost(item.FrontendBaseURL), normalizeBridgeHost(address)
	item.FrontendBaseURL = address
	if !s.addressInSettings() || after == before {
		return
	}
	if s.setup.rehearsal {
		// A file says nothing about the address somebody uses right now.
		if item.DashboardTemporaryHost == "" {
			item.DashboardTemporaryHost = before
		}
		return
	}
	item.DashboardTemporaryHost = ""
	if host := s.visitedHost(r); host != after {
		item.DashboardTemporaryHost = host
	}
}

// closeTemporaryHost ends the second address once an admin is signed in at the
// real one.
func (s *Server) closeTemporaryHost(r *stdhttp.Request, user *domain.User) {
	temporary := s.dashboard.temporary.Load()
	if temporary == nil || *temporary == "" || user.Role != domain.RoleAdmin || s.visitedHost(r) != normalizeBridgeHost(s.dashboardURL()) {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	if err := s.appSettings.SetDashboardTemporaryHost(ctx, ""); err != nil {
		s.logger.Warn("closing the temporary address of the dashboard failed", "error", err)
		return
	}
	s.ApplyDashboardAddress(ctx)
}

// passkeysHere is false where the browser refuses the passkeys of this hub. With
// a fixed address the host can also differ because a proxy in front replaces it.
func (s *Server) passkeysHere(r *stdhttp.Request) bool {
	host := s.visitedHost(r)
	if host == normalizeBridgeHost(s.dashboardURL()) {
		return true
	}
	temporary := s.dashboard.temporary.Load()
	return !s.addressInSettings() && (temporary == nil || host != *temporary)
}

// visitedHost is the name in the address bar of the browser.
func (s *Server) visitedHost(r *stdhttp.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" && s.requestFromTrustedProxy(r) {
		return normalizeBridgeHost(forwarded)
	}
	return normalizeBridgeHost(r.Host)
}
