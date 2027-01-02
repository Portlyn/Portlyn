package proxy

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/netguard"
)

func makeDialControl(blockPrivate bool) func(network, address string, _ syscall.RawConn) error {
	return func(network, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return fmt.Errorf("invalid dial address %q: %w", address, err)
		}
		addr, err := netip.ParseAddr(host)
		if err != nil {
			return fmt.Errorf("unresolved dial address %q", host)
		}
		blocked := netguard.IsBlockedAddr(addr)
		if blockPrivate {
			blocked = netguard.IsBlockedAddrStrict(addr)
		}
		if blocked {
			return fmt.Errorf("connection to blocked address %s denied", host)
		}
		return nil
	}
}

// sharedTransport keeps one transport per kind of target. Routes are rebuilt
// every few seconds, and new connection pools each time would pile up.
func (m *Manager) sharedTransport(base *http.Transport, kind string, build func(*http.Transport) *http.Transport) *http.Transport {
	sum := sha256.Sum256([]byte(kind))
	key := fmt.Sprintf("%p-%s", base, hex.EncodeToString(sum[:]))
	m.transportsMu.Lock()
	defer m.transportsMu.Unlock()
	if transport, ok := m.transports[key]; ok {
		return transport
	}
	transport := build(base)
	if transport == nil {
		return nil
	}
	if len(m.transports) >= 512 {
		for old, unused := range m.transports {
			unused.CloseIdleConnections()
			delete(m.transports, old)
		}
	}
	m.transports[key] = transport
	return transport
}

func insecureUpstreamTransport(base *http.Transport) *http.Transport {
	transport := base.Clone()
	if transport.TLSClientConfig != nil {
		transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	} else {
		transport.TLSClientConfig = &tls.Config{}
	}
	transport.TLSClientConfig.InsecureSkipVerify = true
	return transport
}

func pinnedUpstreamTransport(base *http.Transport, caPEM, serverName string) *http.Transport {
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM([]byte(caPEM)) {
		return nil
	}
	transport := cloneTransportTLS(base)
	transport.TLSClientConfig.RootCAs = pool
	transport.TLSClientConfig.InsecureSkipVerify = false
	if serverName != "" {
		transport.TLSClientConfig.ServerName = serverName
	}
	return transport
}

func serverNameUpstreamTransport(base *http.Transport, serverName string) *http.Transport {
	transport := cloneTransportTLS(base)
	transport.TLSClientConfig.ServerName = serverName
	return transport
}

func cloneTransportTLS(base *http.Transport) *http.Transport {
	transport := base.Clone()
	if transport.TLSClientConfig != nil {
		transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	} else {
		transport.TLSClientConfig = &tls.Config{}
	}
	return transport
}

func upstreamTLSServerName(svc domain.Service, originalTargetURL string) string {
	if override := strings.TrimSpace(svc.UpstreamServerName); override != "" {
		return override
	}
	if u, err := url.Parse(strings.TrimSpace(originalTargetURL)); err == nil {
		return u.Hostname()
	}
	return ""
}

func reverseProxyForTarget(target *url.URL, transport *http.Transport, routePath string, protoForRequest func(*http.Request) string, clientIPForRequest func(*http.Request) string, passHostHeader bool) *httputil.ReverseProxy {
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.Transport = &retryTransport{base: transport, retries: 1, backoff: 100 * time.Millisecond}
	proxy.BufferPool = copyBuffers{}
	originalDirector := proxy.Director
	normalizedRoutePath := normalizePath(routePath)

	proxy.Director = func(req *http.Request) {
		keepListedHeaders(req.Header)
		incomingHost := req.Host
		incomingProto := directProto(req)
		if protoForRequest != nil {
			incomingProto = protoForRequest(req)
		}
		var authoritativeClientIP string
		if clientIPForRequest != nil {
			authoritativeClientIP = clientIPForRequest(req)
		}
		dropForeignAddresses(req.Header)
		originalURI := req.URL.RequestURI()
		req.URL.Path = stripRoutePrefix(normalizedRoutePath, req.URL.Path)
		if req.URL.RawPath != "" {
			req.URL.RawPath = stripRoutePrefix(normalizedRoutePath, req.URL.RawPath)
		}
		if authoritativeClientIP != "" {
			req.Header.Set("X-Forwarded-For", authoritativeClientIP)
		} else {
			req.Header.Del("X-Forwarded-For")
		}
		originalDirector(req)
		if passHostHeader {
			req.Host = incomingHost
		} else {
			req.Host = target.Host
		}
		if authoritativeClientIP != "" {
			req.Header.Set("X-Real-Ip", authoritativeClientIP)
		} else {
			req.Header.Del("X-Real-Ip")
		}
		req.Header.Set("X-Forwarded-Host", normalizeHost(incomingHost))
		req.Header.Set("X-Forwarded-Proto", incomingProto)
		req.Header.Set("X-Forwarded-Uri", originalURI)
		if normalizedRoutePath != "/" {
			req.Header.Set("X-Forwarded-Prefix", normalizedRoutePath)
		} else {
			req.Header.Del("X-Forwarded-Prefix")
		}
	}

	return proxy
}

// dropForeignAddresses removes what a visitor says about their own address in
// ways that the proxy does not set itself. Many apps read X_Forwarded_For as
// X-Forwarded-For.
func dropForeignAddresses(headers http.Header) {
	for name := range headers {
		plain := plainName(name)
		if plain == "forwarded" || strings.Contains(name, "_") && (strings.HasPrefix(plain, "x-forwarded-") || plain == "x-real-ip") {
			delete(headers, name)
		}
	}
}

func (m *Manager) stripPortlynCredentials(r *http.Request) {
	if m.sentPortlynCredential(r) {
		kept := slices.DeleteFunc(slices.Clone(r.Header.Values("Authorization")), m.isPortlynAuthorization)
		r.Header.Del("Authorization")
		for _, value := range kept {
			r.Header.Add("Authorization", value)
		}
	}
	stripPortlynCookies(r.Header)
}

func (m *Manager) sentPortlynCredential(r *http.Request) bool {
	return slices.ContainsFunc(r.Header.Values("Authorization"), m.isPortlynAuthorization)
}

// isPortlynAuthorization also holds for expired tokens, odd spellings of the
// scheme, several credentials that were joined into one header and a token that
// somebody entered as a password.
func (m *Manager) isPortlynAuthorization(value string) bool {
	if m.auth == nil {
		return false
	}
	parts := strings.FieldsFunc(value, func(c rune) bool { return strings.ContainsRune(" \t,;=\"", c) })
	if user, password, ok := basicCredentials(value); ok {
		parts = append(parts, user, password)
	}
	return slices.ContainsFunc(parts, m.auth.IsPortlynCredential)
}

func stripPortlynCookies(headers http.Header) {
	lines := headers.Values("Cookie")
	if len(lines) == 0 {
		return
	}
	kept := make([]string, 0, len(lines))
	removed := false
	for _, line := range lines {
		for _, part := range strings.Split(line, ";") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			name, _, _ := strings.Cut(trimmed, "=")
			if isPortlynCookieName(name) {
				removed = true
				continue
			}
			kept = append(kept, trimmed)
		}
	}
	if !removed {
		return
	}
	headers.Del("Cookie")
	if len(kept) > 0 {
		headers.Set("Cookie", strings.Join(kept, "; "))
	}
}

// dropPortlynCookies keeps an app from replacing the sign-in of its visitors, at
// other services and the dashboard too when it names a wider domain.
func dropPortlynCookies(headers http.Header) {
	lines := slices.DeleteFunc(headers["Set-Cookie"], func(line string) bool {
		name, _, _ := strings.Cut(line, "=")
		return isPortlynCookieName(name)
	})
	if len(lines) == 0 {
		delete(headers, "Set-Cookie")
		return
	}
	headers["Set-Cookie"] = lines
}

func isPortlynCookieName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case auth.SessionCookieName, auth.RefreshCookieName, auth.CSRFCookieName:
		return true
	}
	for _, prefix := range []string{"portlyn_route_access_", auth.ServiceKeyCookiePrefix, targetCookie} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (m *Manager) isTargetDegraded(target string) (bool, string) {
	m.breakersMu.Lock()
	defer m.breakersMu.Unlock()
	state := m.breakers[target]
	if state == nil {
		return false, ""
	}
	if time.Now().UTC().Before(state.degradedUntil) {
		return true, firstNonEmpty(state.lastError, "circuit_open")
	}
	return false, ""
}

func (m *Manager) recordTargetFailure(target string, err error) {
	m.breakersMu.Lock()
	defer m.breakersMu.Unlock()
	state := m.breakers[target]
	if state == nil {
		state = &targetCircuitState{}
		m.breakers[target] = state
	}
	state.consecutiveFailures++
	if err != nil {
		state.lastError = err.Error()
	}
	if state.consecutiveFailures >= 3 {
		state.degradedUntil = time.Now().UTC().Add(breakerPause)
	}
}

const breakerPause = 10 * time.Second

// hangs is true when no connection came about in time. Only then does the
// breaker save anybody a wait. A refused connection fails at once, and an app
// that is starting should be back with the next click.
func hangs(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial" && op.Timeout()
}

func (m *Manager) recordTargetSuccess(target string) {
	m.breakersMu.Lock()
	defer m.breakersMu.Unlock()
	delete(m.breakers, target)
}

func (t *retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	attempts := 1 + t.retries
	if attemptOf(req.Context()) != nil {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		resp, err := base.RoundTrip(req)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		var op *net.OpError
		if !isIdempotentMethod(req.Method) || attempt+1 >= attempts || !errors.As(err, &op) || op.Op != "dial" || op.Timeout() {
			break
		}
		select {
		case <-req.Context().Done():
			return nil, lastErr
		case <-time.After(t.backoff):
		}
	}
	return nil, lastErr
}

func isIdempotentMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

var copyBufferPool = sync.Pool{New: func() any { return new([32 << 10]byte) }}

type copyBuffers struct{}

func (copyBuffers) Get() []byte { return copyBufferPool.Get().(*[32 << 10]byte)[:] }

func (copyBuffers) Put(buffer []byte) { copyBufferPool.Put((*[32 << 10]byte)(buffer)) }
