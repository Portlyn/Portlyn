package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portlyn/internal/config"
	"portlyn/internal/proxy"
)

// serveThroughHub sends a request the way it arrives in production: the proxy of
// the hub passes it on to its own API over loopback.
func serveThroughHub(t *testing.T, server *Server, remoteAddr string, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	api := httptest.NewServer(server.Router())
	defer api.Close()
	hub := proxy.NewManager(nil, nil, nil, server.auth, nil, nil, nil, proxy.ManagerOptions{
		AdminHost:         "portlyn.example.com",
		AdminAPITargetURL: api.URL,
		TrustedProxyCIDRs: server.cfg.TrustedProxyCIDRs,
	})
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	hub.Handler().ServeHTTP(rec, req)
	return rec
}

func newServerBehindProxies(t *testing.T, proxies ...string) *Server {
	t.Helper()
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) {
		cfg.AllowInsecureDevMode = false
		cfg.ExposeAuthTokens = true
		cfg.OTP.ResponseIncludesCode = false
		cfg.NodeRequireHTTPS = true
		cfg.NodeTrustForwardedProto = true
		cfg.TrustedProxyCIDRs = append(proxies, "127.0.0.1/32", "::1/128")
		cfg.BreakGlassEnabled = true
		cfg.BreakGlassToken = "emergency"
		cfg.BreakGlassTTL = time.Minute
		cfg.BreakGlassAllowCIDRs = []string{"127.0.0.1/32", "::1/128"}
	})
	t.Cleanup(cleanup)
	return server
}

func apiRequest(t *testing.T, server *Server, path, body string, header map[string]string) *http.Request {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "http://portlyn.example.com"+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	token := mustIssueCSRFToken(t, server)
	req.Header.Set("X-CSRF-Token", token)
	req.AddCookie(&http.Cookie{Name: "portlyn_csrf", Value: token})
	for name, value := range header {
		req.Header.Set(name, value)
	}
	return req
}

func TestAPISeesTheClientBehindAFrontProxy(t *testing.T) {
	server := newServerBehindProxies(t, "10.10.11.14/32")
	loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	sessionFrom := func(remoteAddr string, header map[string]string) (string, bool) {
		rec := serveThroughHub(t, server, remoteAddr, apiRequest(t, server, "/api/v1/auth/login", `{"email":"admin@example.com","password":"StrongPass123!"}`, header))
		if rec.Code != http.StatusOK {
			t.Fatalf("login from %s: %d %s", remoteAddr, rec.Code, rec.Body.String())
		}
		var address string
		if err := server.db.Raw("SELECT remote_addr FROM sessions ORDER BY id DESC LIMIT 1").Scan(&address).Error; err != nil {
			t.Fatal(err)
		}
		secure := false
		for _, cookie := range rec.Result().Cookies() {
			secure = secure || (cookie.Name == "portlyn_session" && cookie.Secure)
		}
		return address, secure
	}

	cases := []struct {
		name, from string
		header     map[string]string
		address    string
		secure     bool
	}{
		{"front proxy", "10.10.11.14:4000", map[string]string{"X-Forwarded-For": "198.51.100.7", "X-Forwarded-Proto": "https"}, "198.51.100.7", true},
		{"front proxy with a faked first hop", "10.10.11.14:4000", map[string]string{"X-Forwarded-For": "127.0.0.1, 198.51.100.7", "X-Forwarded-Proto": "https"}, "198.51.100.7", true},
		{"direct visitor who fakes the headers", "198.51.100.9:4000", map[string]string{"X-Forwarded-For": "127.0.0.1", "X-Real-Ip": "127.0.0.1", "X-Forwarded-Proto": "https"}, "198.51.100.9", false},
	}
	for _, tt := range cases {
		if address, secure := sessionFrom(tt.from, tt.header); address != tt.address || secure != tt.secure {
			t.Errorf("%s: got %s, secure %v", tt.name, address, secure)
		}
	}
}

func TestNodesEnrollBehindAProxyThatEndsTLS(t *testing.T) {
	server := newServerBehindProxies(t, "10.10.11.14/32")
	enroll := func(remoteAddr string) int {
		req := httptest.NewRequest(http.MethodPost, "http://portlyn.example.com/api/v1/nodes/enroll", bytes.NewBufferString(`{"token":"unknown","name":"attic"}`))
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		req.Header.Set("X-Forwarded-Proto", "https")
		return serveThroughHub(t, server, remoteAddr, req).Code
	}
	if code := enroll("10.10.11.14:4000"); code == http.StatusUpgradeRequired {
		t.Fatal("https of the front proxy is not recognized")
	}
	if code := enroll("198.51.100.9:4000"); code != http.StatusUpgradeRequired {
		t.Fatalf("anybody can claim https: %d", code)
	}
}

func TestEmergencySignInStaysOnItsNetworks(t *testing.T) {
	server := newServerBehindProxies(t, "10.10.11.14/32")
	https := map[string]string{"X-Forwarded-Proto": "https"}
	with := func(extra map[string]string) map[string]string {
		header := map[string]string{"X-Forwarded-Proto": "https"}
		for name, value := range extra {
			header[name] = value
		}
		return header
	}
	cases := []struct {
		name, from string
		header     map[string]string
		allowed    bool
	}{
		{"visitor behind the front proxy", "10.10.11.14:1", with(map[string]string{"X-Forwarded-For": "198.51.100.7"}), false},
		{"front proxy that hides the visitor", "10.10.11.14:1", https, false},
		{"front proxy on this machine that hides the visitor", "127.0.0.1:1", https, false},
		{"visitor who claims to be local", "127.0.0.1:1", with(map[string]string{"X-Forwarded-For": "127.0.0.1", "X-Real-Ip": "127.0.0.1"}), false},
		{"visitor who claims to be local in IPv6 style", "127.0.0.1:1", with(map[string]string{"X-Real-Ip": "::ffff:127.0.0.1"}), false},
		{"direct visitor", "198.51.100.9:1", with(map[string]string{"X-Forwarded-For": "127.0.0.1"}), false},
		{"this machine", "127.0.0.1:1", nil, true},
	}
	for _, tt := range cases {
		rec := serveThroughHub(t, server, tt.from, apiRequest(t, server, "/api/v1/auth/break-glass/login", `{"email":"a@example.com","password":"StrongPass123!","token":"not-the-emergency-token"}`, tt.header))
		if refused := rec.Code == http.StatusForbidden; refused == tt.allowed {
			t.Errorf("%s: %d %s", tt.name, rec.Code, rec.Body.String())
		}
	}
}

func TestAPIReadsEveryLineOfForwardedAddresses(t *testing.T) {
	server := newServerBehindProxies(t, "10.10.11.14/32")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.RemoteAddr = "10.10.11.14:4000"
	req.Header["X-Forwarded-For"] = []string{"192.168.1.7", "198.51.100.7"}
	if got := server.clientIPForRequest(req); got != "198.51.100.7" {
		t.Fatalf("the visitor picked the address %s", got)
	}
}
