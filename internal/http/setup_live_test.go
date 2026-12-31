package http

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
	"portlyn/internal/tunnel"
)

func newSetupHub(t *testing.T) *hubFixture {
	t.Helper()
	hub := newHub(t)
	hub.proxy = proxy.NewManager(store.NewRoutingStore(hub.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(),
		hub.auth, hub.audit, hub.logger, nil, proxy.ManagerOptions{ServiceDeploymentStore: hub.services})
	return hub
}

func (h *hubFixture) tunnelSetup(more string) string {
	return fmt.Sprintf("settings:\n  tunnel_enabled: true\n  tunnel_server_endpoint: 127.0.0.1:%d\n  tunnel_listen_port: %d\n%s", h.port, h.port, more)
}

func TestSetupStartsAndMovesTheTunnel(t *testing.T) {
	hub := newSetupHub(t)
	hub.cfg.AllowInsecureDevMode = true
	written := filepath.Join(t.TempDir(), "server.conf")
	start := hub.tunnelSetup("  tunnel_config_path: " + written + "\n")
	applySetup(t, hub.Server, start, SetupOptions{DryRun: true})
	if _, err := os.Stat(written); err == nil || hub.tunnel.Server().Started() || hub.settings().TunnelEnabled {
		t.Fatalf("a dry run touched the tunnel, %v", err)
	}
	applySetup(t, hub.Server, start, SetupOptions{})
	if _, err := os.Stat(written); err != nil || !hub.tunnel.Server().Started() {
		t.Fatalf("the tunnel is not running, %v", err)
	}

	_, token := hub.installToken(`{"name":"home"}`)
	machine := hub.enroll(token, "")
	commands := hub.connect(machine)
	applySetup(t, hub.Server, "settings:\n  tunnel_cidr: 10.77.0.0/24\n", SetupOptions{})
	hub.expect(commands, tunnel.CommandRefresh)
	if node := hub.node(machine.Node.ID); node.WGTunnelIP != "10.77.0.2" || hub.settings().TunnelServerTunnelIP != "10.77.0.1" {
		t.Fatalf("node %s, server %s", node.WGTunnelIP, hub.settings().TunnelServerTunnelIP)
	}

	taken, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.LocalAddr().(*net.UDPAddr).Port
	if _, err := hub.ApplySetup(context.Background(), parseSetup(t, fmt.Sprintf("settings:\n  tunnel_listen_port: %d\n", port)), SetupOptions{}); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("a taken port: %v", err)
	}
	if hub.settings().TunnelListenPort != hub.port || !hub.tunnel.Server().Started() {
		t.Fatal("the refused setup changed the tunnel")
	}
}

func TestSetupTellsADeletedNodeToStop(t *testing.T) {
	hub := newSetupHub(t).on()
	_, token := hub.installToken(`{"name":"home"}`)
	commands := hub.connect(hub.enroll(token, ""))
	applySetup(t, hub.Server, "nodes:\n  - name: other\n", SetupOptions{Prune: true})
	hub.expect(commands, tunnel.CommandRemoved)
	if len(hub.tunnel.PeerHandshakes()) != 0 {
		t.Fatal("the deleted node can still connect")
	}
}

func TestSetupClosesTheDevicesOfAPerson(t *testing.T) {
	hub := newSetupHub(t).on()
	lena, _ := hub.member("lena@example.com")
	bundle, device, err := hub.tunnel.Provision(context.Background(), tunnel.NewDevice{Name: "Phone", UserID: &lena.ID})
	if err != nil {
		t.Fatal(err)
	}
	stack := hub.join(tunnel.RenderClientConfig(*bundle), "")
	deadline := time.Now().Add(5 * time.Second)
	for hub.tunnel.PeerHandshakes()[device.WGPublicKey].IsZero() {
		if time.Now().After(deadline) {
			t.Fatal("no handshake")
		}
		_, _ = open(stack, "wiki.example.test")
	}
	applySetup(t, hub.Server, "users:\n  - email: lena@example.com\n    active: false\n", SetupOptions{})
	if _, open := hub.tunnel.PeerHandshakes()[device.WGPublicKey]; open {
		t.Fatal("the device of a deactivated person is still connected")
	}
	exported, err := hub.ExportSetup(context.Background(), 0)
	if err != nil || strings.Contains(string(exported), "Phone") || strings.Contains(string(exported), device.WGPublicKey) {
		t.Fatalf("devices belong to no file, %v\n%s", err, exported)
	}
}

func TestATunnelTurnedOffByAFileStaysOff(t *testing.T) {
	hub := newSetupHub(t)
	hub.browser = "203.0.113.9"
	hub.cfg.TrustedProxyCIDRs = []string{"192.0.2.1/32"}
	path := filepath.Join(t.TempDir(), "home.yaml")
	if err := os.WriteFile(path, []byte("settings:\n  tunnel_enabled: false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if hub.applySetupFile(context.Background(), path, nil).failed {
		t.Fatal(hub.setup.problem)
	}
	for _, path := range []string{"/clients", "/node-enrollment-tokens"} {
		var failure apiFailure
		if status := hub.call(http.MethodPost, path, `{"name":"Phone"}`, &failure); status != http.StatusConflict || failure.Error.Code != "comes_from_file" || hub.settings().TunnelEnabled {
			t.Errorf("%s: %d %+v", path, status, failure)
		}
	}
}

func TestSetupAppliesTheRequestLogRightAway(t *testing.T) {
	server := newSetupTestServer(t)
	recorder, err := accesslog.New(accesslog.Options{Capacity: 5, Settings: RequestLogRules(server.appSettings)})
	if err != nil {
		t.Fatal(err)
	}
	defer recorder.Close()
	server.SetAccessLog(recorder)
	const off = "settings:\n  request_log_enabled: false\n"
	if applySetup(t, server, off, SetupOptions{DryRun: true}); !recorder.Enabled() {
		t.Fatal("a dry run turned the request log off")
	}
	if applySetup(t, server, off, SetupOptions{}); recorder.Enabled() {
		t.Fatal("requests are still recorded")
	}
}

func TestSetupRequestsCertificatesOnlyWhenApplied(t *testing.T) {
	server := newCertificateServer(t)
	t.Setenv("TEST_SETUP_TOKEN", "dns-secret")
	checks := 0
	server.openDNSProvider = func(string, map[string]string) (dnsClient, error) {
		checks++
		return server.provider, nil
	}
	const text = `
dns_providers:
  - { name: cf, type: cloudflare, config: { api_token: { env: TEST_SETUP_TOKEN } } }
domains:
  - { name: example.com, dns_provider: cf }
services:
  - { name: Wiki, domain: example.com, subdomain: wiki, target_url: "http://10.0.0.5:80" }
`
	certificates := func() (names []string) {
		items, err := server.certificates.List(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			names = append(names, item.PrimaryDomain)
		}
		return names
	}
	applySetup(t, server.Server, text, SetupOptions{DryRun: true})
	if checks != 0 || len(certificates()) != 0 {
		t.Fatalf("a dry run asked the DNS provider %d times and requested %v", checks, certificates())
	}
	applySetup(t, server.Server, text, SetupOptions{})
	if checks != 1 || !slices.Contains(certificates(), "*.example.com") {
		t.Fatalf("%d checks, certificates %v", checks, certificates())
	}
	stored, err := server.dnsProviders.List(context.Background())
	if err != nil || stored[0].LastTestStatus != domain.DNSTestOK {
		t.Fatalf("%+v %v", stored, err)
	}
	applySetup(t, server.Server, strings.Replace(text, ", dns_provider: cf", "", 1), SetupOptions{})
	if domains, _ := server.domains.List(context.Background()); domains[0].DNSProviderID != nil {
		t.Fatal("the domain keeps a provider that left the file")
	}
}
