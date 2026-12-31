package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"testing"

	"portlyn/internal/domain"
)

func (h *hubFixture) settings() *domain.AppSettings {
	h.t.Helper()
	settings, err := h.appSettings.Get(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return settings
}

func (h *hubFixture) change(change func(*domain.AppSettings)) {
	h.t.Helper()
	settings := h.settings()
	change(settings)
	if err := h.appSettings.Upsert(context.Background(), settings); err != nil {
		h.t.Fatal(err)
	}
}

func TestFirstNodeTurnsTheTunnelOn(t *testing.T) {
	proxied := netip.MustParseAddr("104.21.3.4")
	names := map[string][]netip.Addr{
		"hub.example.com":     {netip.MustParseAddr("203.0.113.9")},
		"proxied.example.com": {proxied, netip.MustParseAddr("2606:4700:3030::1")},
		"loop.example.com":    {netip.MustParseAddr("127.0.0.1")},
	}
	for _, tc := range []struct {
		name, configured, browser string
		publicPort                int
		endpoint, code            string
	}{
		{"name of the dashboard", "https://hub.example.com", "hub.example.com", 0, "hub.example.com", ""},
		{"published port", "https://hub.example.com:8443", "hub.example.com", 443, "hub.example.com:443", ""},
		{"opened by address", "https://later.example.com", "203.0.113.9:8000", 0, "203.0.113.9", ""},
		{"name only the browser knows", "http://localhost", "hub.lan", 0, "hub.lan", ""},
		{"localhost", "http://localhost:3000", "localhost:8000", 0, "", "tunnel_address_local"},
		{"name of this machine", "https://loop.example.com", "127.0.0.1", 0, "", "tunnel_address_local"},
		{"cloudflare", "https://proxied.example.com", "proxied.example.com", 0, "", "tunnel_address_proxied"},
		{"cloudflare, opened by address", "https://proxied.example.com", "203.0.113.9", 0, "203.0.113.9", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hub := newHub(t)
			hub.cfg.TunnelPublicPort = tc.publicPort
			hub.cfg.TrustedProxyCIDRs = []string{"192.0.2.1/32"}
			hub.lookupHost = func(_ context.Context, host string) ([]netip.Addr, error) {
				if found, ok := names[host]; ok {
					return found, nil
				}
				return nil, errors.New("no such host")
			}
			hub.change(func(settings *domain.AppSettings) {
				settings.FrontendBaseURL, settings.TunnelListenPort = tc.configured, hub.port
			})
			hub.browser = tc.browser
			var failure apiFailure
			status := hub.call(http.MethodPost, "/node-enrollment-tokens", `{"name":"home"}`, &failure)
			settings := hub.settings()
			if tc.code != "" {
				if status != http.StatusConflict || failure.Error.Code != tc.code || settings.TunnelEnabled {
					t.Fatalf("got %d %+v, enabled %v", status, failure, settings.TunnelEnabled)
				}
				return
			}
			if status != http.StatusCreated || !settings.TunnelEnabled || settings.TunnelServerEndpoint != tc.endpoint || !hub.tunnel.Server().Started() {
				t.Fatalf("got %d %+v, endpoint %q", status, failure, settings.TunnelServerEndpoint)
			}
		})
	}
}

func TestFirstDeviceTurnsTheTunnelOn(t *testing.T) {
	hub := newHub(t)
	hub.change(func(settings *domain.AppSettings) { settings.TunnelListenPort = hub.port })
	hub.browser = "203.0.113.9"
	hub.cfg.TrustedProxyCIDRs = []string{"192.0.2.1/32"}
	if status := hub.call(http.MethodPost, "/clients", `{"name":"Phone"}`, nil); status != http.StatusCreated {
		t.Fatalf("create device: %d", status)
	}
	if settings := hub.settings(); !settings.TunnelEnabled || settings.TunnelServerEndpoint != "203.0.113.9" {
		t.Fatalf("enabled %v, endpoint %q", settings.TunnelEnabled, settings.TunnelServerEndpoint)
	}
}

func TestTakenTunnelPortIsReportedAtOnce(t *testing.T) {
	hub := newHub(t)
	taken, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.LocalAddr().(*net.UDPAddr).Port
	hub.change(func(settings *domain.AppSettings) {
		settings.TunnelListenPort, settings.TunnelServerEndpoint = port, "hub.example.com"
	})
	var failure apiFailure
	if status := hub.call(http.MethodPost, "/node-enrollment-tokens", `{"name":"home"}`, &failure); status != http.StatusConflict || failure.Error.Code != "tunnel_port_in_use" {
		t.Fatalf("got %d %+v", status, failure)
	}

	hub.on()
	if status := hub.call(http.MethodPatch, "/tunnel/settings", fmt.Sprintf(`{"listen_port":%d}`, port), &failure); status != http.StatusConflict || failure.Error.Code != "tunnel_port_in_use" {
		t.Fatalf("got %d %+v", status, failure)
	}
	if hub.settings().TunnelListenPort != hub.port {
		t.Fatalf("saved port %d", hub.settings().TunnelListenPort)
	}
}

func TestTunnelSettingsAreChecked(t *testing.T) {
	hub := newHub(t).on()
	var failure apiFailure
	patch := func(body string) (int, string) {
		failure = apiFailure{}
		status := hub.call(http.MethodPatch, "/tunnel/settings", body, &failure)
		return status, failure.Error.Code
	}
	if status, code := patch(`{"server_endpoint":"104.16.1.1"}`); status != http.StatusConflict || code != "tunnel_address_proxied" {
		t.Errorf("address of Cloudflare: %d %s", status, code)
	}
	hub.cfg.AllowInsecureDevMode = false
	if status, code := patch(`{"server_endpoint":"localhost"}`); status != http.StatusConflict || code != "tunnel_address_local" {
		t.Errorf("localhost: %d %s", status, code)
	}
	hub.inContainer = true
	hub.change(func(settings *domain.AppSettings) { settings.TunnelListenPort = domain.DefaultTunnelPort })
	if status, code := patch(`{"listen_port":51999}`); status != http.StatusBadRequest || code != "tunnel_port_fixed" {
		t.Errorf("port in a container: %d %s", status, code)
	}
	var settings tunnelStatusResponse
	if hub.call(http.MethodGet, "/tunnel/settings", "", &settings); !settings.PortFixed {
		t.Error("the port is not reported as fixed")
	}

	if status := hub.call(http.MethodPost, "/nodes", `{"name":"home","status":"unknown","advertised_subnets":"10.42.7.0/24"}`, &failure); status != http.StatusConflict || failure.Error.Code != "tunnel_network_overlap" {
		t.Errorf("subnet inside the tunnel: %d %s", status, failure.Error.Code)
	}
}
