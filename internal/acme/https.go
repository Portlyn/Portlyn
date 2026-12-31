package acme

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"portlyn/internal/dnscheck"
	"portlyn/internal/domain"
)

type httpsState struct {
	serving   atomic.Bool
	suspended atomic.Bool
}

// SetServing is called as soon as the hub answers over HTTPS.
func (m *Manager) SetServing() { m.https.serving.Store(true) }

// Suspend stops automatic certificates when nothing could serve them.
func (m *Manager) Suspend() { m.https.suspended.Store(true) }

// Active tells whether the hub requests certificates.
func (m *Manager) Active() bool {
	return m.httpMagic != nil && !m.https.suspended.Load()
}

// HTTPSSettings are the values from the dashboard, or the fixed ones from the
// environment.
type HTTPSSettings struct {
	Redirect      bool
	RedirectFixed bool
	Email         string
	EmailFixed    bool
}

func (m *Manager) HTTPSSettings(ctx context.Context) (HTTPSSettings, error) {
	settings, err := m.settings.Get(ctx)
	if err != nil {
		return HTTPSSettings{}, err
	}
	out := HTTPSSettings{Redirect: settings.RedirectHTTPToHTTPS, Email: settings.ACMEEmail}
	if fixed := m.cfg.RedirectHTTPToHTTPS; fixed != nil {
		out.Redirect, out.RedirectFixed = *fixed, true
	}
	if fixed := strings.TrimSpace(m.cfg.ACMEEmail); fixed != "" {
		out.Email, out.EmailFixed = fixed, true
	}
	return out, nil
}

func (m *Manager) email(ctx context.Context) string {
	settings, err := m.HTTPSSettings(ctx)
	if err != nil {
		return strings.TrimSpace(m.cfg.ACMEEmail)
	}
	return settings.Email
}

const (
	redirectMaxAge        = 10 * time.Second
	redirectLookupTimeout = 2 * time.Second
)

type redirectState struct {
	mu    sync.Mutex
	on    bool
	until time.Time
}

// ReloadSettings makes changed settings count for the next request. Other hubs
// notice them within seconds.
func (m *Manager) ReloadSettings() {
	m.redirect.mu.Lock()
	defer m.redirect.mu.Unlock()
	m.redirect.until = time.Time{}
}

func (m *Manager) redirects(ctx context.Context) bool {
	if !m.https.serving.Load() {
		return false
	}
	m.redirect.mu.Lock()
	on, stale := m.redirect.on, time.Now().After(m.redirect.until)
	if stale {
		m.redirect.until = time.Now().Add(redirectMaxAge)
	}
	m.redirect.mu.Unlock()
	if !stale {
		return on
	}
	// Outside of the lock, a slow database must not hold up every visitor.
	ctx, cancel := context.WithTimeout(ctx, redirectLookupTimeout)
	defer cancel()
	settings, err := m.HTTPSSettings(ctx)
	if err != nil {
		return on
	}
	on = settings.Redirect && m.worthRedirecting(ctx)
	m.redirect.mu.Lock()
	defer m.redirect.mu.Unlock()
	m.redirect.on = on
	return on
}

// Without any certificate the redirect would only lead to a browser warning.
func (m *Manager) worthRedirecting(ctx context.Context) bool {
	return m.cfg.ACMERequired || m.HasStaticCertificate() || m.tlsStore.Any(ctx)
}

// RedirectHandler sends visitors to HTTPS while the redirect is turned on.
func (m *Manager) RedirectHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.redirects(r.Context()) || m.arrivedOverHTTPS(r) {
			next.ServeHTTP(w, r)
			return
		}
		host := r.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
			if strings.Contains(name, ":") {
				host = "[" + name + "]"
			}
		}
		if _, port, err := net.SplitHostPort(m.cfg.ProxyHTTPSAddr); err == nil && port != "" && port != "443" {
			host += ":" + port
		}
		http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
	})
}

// A trusted proxy in front may already have ended the encrypted connection.
// Sending its visitors to HTTPS again would go round in circles.
func (m *Manager) arrivedOverHTTPS(r *http.Request) bool {
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		return false
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	for _, value := range m.cfg.TrustedProxyCIDRs {
		if prefix, err := netip.ParsePrefix(strings.TrimSpace(value)); err == nil && prefix.Contains(peer.Addr().Unmap()) {
			return true
		}
	}
	return false
}

func (m *Manager) addressHints(ctx context.Context) dnscheck.Hints {
	settings, err := m.settings.Get(ctx)
	if err != nil {
		settings = &domain.AppSettings{}
	}
	return dnscheck.Hints{
		Fixed: settings.PublicAddresses,
		Hosts: []string{settings.TunnelServerEndpoint, settings.FrontendBaseURL, m.cfg.FrontendBaseURL},
	}
}
