package acme

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

func (m *Manager) TLSConfig() *tls.Config {
	clientAuth := tls.NoClientCert
	if m.cfg.RequestClientCert {
		clientAuth = tls.RequestClientCert
	}
	base := &tls.Config{
		MinVersion:     tls.VersionTLS12,
		ClientAuth:     clientAuth,
		GetCertificate: m.GetCertificate,
		NextProtos:     []string{"h2", "http/1.1"},
	}
	config := base.Clone()
	config.GetConfigForClient = m.configForClient(base)
	return config
}

func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	serverName := normalizeDomain(hello.ServerName)
	if serverName != "" {
		ctx, cancel := context.WithTimeout(helloContext(hello), handshakeLookupTimeout)
		defer cancel()
		cert, err := m.tlsStore.GetCertificate(ctx, serverName)
		if err == nil && cert != nil {
			return cert, nil
		}
		if wildcardName := wildcardDomainForHost(serverName); wildcardName != "" {
			cert, err = m.tlsStore.GetCertificate(ctx, wildcardName)
			if err == nil && cert != nil {
				return cert, nil
			}
		}
	}

	if m.httpMagic != nil && serverName != "" {
		cert, err := m.httpMagic.GetCertificate(hello)
		if err == nil && cert != nil {
			return cert, nil
		}
	}

	m.mu.RLock()
	if m.staticCert != nil {
		cert := m.staticCert
		m.mu.RUnlock()
		return cert, nil
	}
	m.mu.RUnlock()

	bootstrapName := serverName
	if bootstrapName == "" {
		bootstrapName = localIPFromHello(hello)
	}
	if bootstrapName == "" {
		bootstrapName = m.bootstrapFallbackHost()
	}
	if bootstrapName != "" {
		if cert, err := m.bootstrapCertFor(bootstrapName); err == nil {
			return cert, nil
		}
	}
	return nil, fmt.Errorf("no tls certificate available")
}

const handshakeLookupTimeout = 3 * time.Second

func helloContext(hello *tls.ClientHelloInfo) context.Context {
	if hello != nil {
		if ctx := hello.Context(); ctx != nil {
			return ctx
		}
	}
	return context.Background()
}

func localIPFromHello(hello *tls.ClientHelloInfo) string {
	if hello == nil || hello.Conn == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(hello.Conn.LocalAddr().String())
	if err != nil {
		return ""
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.IsLoopback() || addr.IsUnspecified() {
		return ""
	}
	return host
}

func (m *Manager) bootstrapFallbackHost() string {
	if parsed, err := url.Parse(strings.TrimSpace(m.cfg.FrontendBaseURL)); err == nil {
		if host := parsed.Hostname(); host != "" {
			return normalizeDomain(host)
		}
	}
	return "localhost"
}

const (
	selfSignedRenewBefore     = time.Hour
	maxSelfSignedCacheEntries = 256
)

func selfSignedCertFresh(cert *tls.Certificate, now time.Time) bool {
	return cert != nil && cert.Leaf != nil && now.Before(cert.Leaf.NotAfter.Add(-selfSignedRenewBefore))
}

func (m *Manager) bootstrapCertFor(hostname string) (*tls.Certificate, error) {
	now := time.Now()
	m.selfSignedMu.RLock()
	if cert, ok := m.selfSignedCache[hostname]; ok && selfSignedCertFresh(cert, now) {
		m.selfSignedMu.RUnlock()
		return cert, nil
	}
	m.selfSignedMu.RUnlock()

	cert, err := generateSelfSignedCert(hostname)
	if err != nil {
		return nil, err
	}

	m.selfSignedMu.Lock()
	if existing, ok := m.selfSignedCache[hostname]; ok && selfSignedCertFresh(existing, now) {
		m.selfSignedMu.Unlock()
		return existing, nil
	}
	if len(m.selfSignedCache) >= maxSelfSignedCacheEntries {
		m.selfSignedCache = make(map[string]*tls.Certificate)
	}
	m.selfSignedCache[hostname] = cert
	m.selfSignedMu.Unlock()
	return cert, nil
}

func wildcardDomainForHost(host string) string {
	normalized := normalizeDomain(host)
	if normalized == "" || strings.HasPrefix(normalized, "*.") {
		return ""
	}
	labels := strings.Split(normalized, ".")
	if len(labels) < 3 {
		return ""
	}
	return "*." + strings.Join(labels[1:], ".")
}
