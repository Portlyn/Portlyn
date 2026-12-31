package tunnel

import (
	"context"
	"errors"
	"net"
	"testing"

	"portlyn/internal/domain"
)

func newSettingsManager(t *testing.T, nodes ...*domain.Node) (*Manager, *stubSettingsRepo, *fakeClientRepo) {
	t.Helper()
	settings := &stubSettingsRepo{settings: &domain.AppSettings{TunnelListenPort: freeUDPPort(t), TunnelCIDR: "10.42.0.0/16", TunnelServerTunnelIP: "10.42.0.1"}}
	clients := &fakeClientRepo{}
	manager := NewManager(newStubNodeRepo(nodes...), clients, settings)
	server := NewServer(ServerOptions{})
	t.Cleanup(server.Stop)
	manager.AttachServer(server)
	return manager, settings, clients
}

func settingCode(err error) string {
	if setting, ok := errors.AsType[*SettingError](err); ok {
		return setting.Code
	}
	return ""
}

func TestUpdateSettingsRefusesWhatCannotWork(t *testing.T) {
	manager, repo, _ := newSettingsManager(t, &domain.Node{ID: 1, Name: "home", AdvertisedSubnets: "192.168.1.0/24"})
	ctx := context.Background()
	on, before := true, *repo.settings
	for _, tc := range []struct {
		code   string
		change SettingsChange
	}{
		{"tunnel_address_missing", SettingsChange{}},
		{"tunnel_address_invalid", SettingsChange{Endpoint: new("https://hub.example.com")}},
		{"tunnel_address_invalid", SettingsChange{Endpoint: new("hub.example.com:0")}},
		{"tunnel_address_invalid", SettingsChange{Endpoint: new("0.0.0.0:51820")}},
		{"tunnel_port_invalid", SettingsChange{Endpoint: new("hub.example.com"), ListenPort: new(70000)}},
		{"tunnel_network_invalid", SettingsChange{Endpoint: new("hub.example.com"), CIDR: new("8.8.0.0/16")}},
		{"tunnel_network_invalid", SettingsChange{Endpoint: new("hub.example.com"), CIDR: new("10.42.0.0")}},
		{"tunnel_network_server", SettingsChange{Endpoint: new("hub.example.com"), ServerTunnelIP: new("10.43.0.1")}},
		{"tunnel_network_server", SettingsChange{Endpoint: new("hub.example.com"), ServerTunnelIP: new("10.42.0.0")}},
		{"tunnel_network_overlap", SettingsChange{Endpoint: new("hub.example.com"), CIDR: new("192.168.0.0/16")}},
	} {
		tc.change.Enabled = &on
		if _, err := manager.UpdateSettings(ctx, tc.change); settingCode(err) != tc.code {
			t.Errorf("%s: got %v", tc.code, err)
		}
	}
	if repo.settings.TunnelEnabled || repo.settings.TunnelServerEndpoint != before.TunnelServerEndpoint {
		t.Fatalf("a refused change was saved: %+v", repo.settings)
	}
}

func TestUpdateSettingsKeepsRunningWhenThePortIsTaken(t *testing.T) {
	manager, repo, _ := newSettingsManager(t)
	ctx := context.Background()
	if _, err := manager.UpdateSettings(ctx, SettingsChange{Enabled: new(true), Endpoint: new("hub.example.com")}); err != nil {
		t.Fatal(err)
	}
	port := repo.settings.TunnelListenPort
	if repo.settings.TunnelServerPrivateKey == "" || !manager.Server().Started() {
		t.Fatal("the tunnel is not running")
	}
	taken, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	other := taken.LocalAddr().(*net.UDPAddr).Port
	if _, err := manager.UpdateSettings(ctx, SettingsChange{ListenPort: &other}); settingCode(err) != "tunnel_port_in_use" {
		t.Fatalf("got %v", err)
	}
	if repo.settings.TunnelListenPort != port || !manager.Server().Started() || manager.StartError() != nil {
		t.Fatalf("port %d, started %v, %v", repo.settings.TunnelListenPort, manager.Server().Started(), manager.StartError())
	}

	repo.settings.TunnelListenPort = other
	if err := manager.Sync(ctx); settingCode(err) != "tunnel_port_in_use" || manager.StartError() == nil {
		t.Fatalf("sync onto a taken port: %v", err)
	}
	_ = taken.Close()
	if err := manager.Sync(ctx); err != nil || manager.StartError() != nil {
		t.Fatalf("the port is free again: %v", err)
	}
	if manager.Server().config.port != other {
		t.Fatalf("a change of another hub was not applied, port is %d", manager.Server().config.port)
	}

	if _, err := manager.UpdateSettings(ctx, SettingsChange{Enabled: new(false)}); err != nil || manager.Server().Started() {
		t.Fatalf("still running, %v", err)
	}
}

func TestChangingTheNetworkMovesNodesAndMarksDevices(t *testing.T) {
	node := &domain.Node{ID: 1, Name: "home", WGPublicKey: mustKeyPair(t).PublicKey, WGTunnelIP: "10.42.0.2", AdvertisedSubnets: "192.168.1.0/24"}
	manager, repo, clients := newSettingsManager(t, node)
	ctx := context.Background()
	if _, err := manager.UpdateSettings(ctx, SettingsChange{Enabled: new(true), Endpoint: new("hub.example.com")}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := manager.ProvisionClient(ctx, "Phone", "", DeviceAccess{NodeIDs: []uint{1}}); err != nil {
		t.Fatal(err)
	}
	if err := manager.MarkOutdated(ctx, clients.clients); err != nil || clients.clients[0].Outdated {
		t.Fatalf("a fresh config counts as outdated, %v", err)
	}
	if _, err := manager.UpdateSettings(ctx, SettingsChange{CIDR: new("10.77.0.5/24")}); err != nil {
		t.Fatal(err)
	}
	if repo.settings.TunnelCIDR != "10.77.0.0/24" || repo.settings.TunnelServerTunnelIP != "10.77.0.1" {
		t.Fatalf("network %s, server %s", repo.settings.TunnelCIDR, repo.settings.TunnelServerTunnelIP)
	}
	moved, _ := manager.nodes.GetByID(ctx, 1)
	if moved.WGTunnelIP != "10.77.0.2" || clients.clients[0].WGTunnelIP != "10.77.0.3" {
		t.Fatalf("node %s, device %s", moved.WGTunnelIP, clients.clients[0].WGTunnelIP)
	}
	if err := manager.MarkOutdated(ctx, clients.clients); err != nil || !clients.clients[0].Outdated {
		t.Fatalf("the device was not marked, %v", err)
	}
}

func TestSplitEndpoint(t *testing.T) {
	for raw, want := range map[string]struct {
		host string
		port int
	}{
		"vpn.example.com":        {"vpn.example.com", 0},
		"vpn.example.com:443":    {"vpn.example.com", 443},
		"203.0.113.9:51820":      {"203.0.113.9", 51820},
		"[2001:db8::1]:51820":    {"2001:db8::1", 51820},
		"2001:db8::1":            {"2001:db8::1", 0},
		"vpn.example.com/path":   {"", 0},
		"user@vpn.example.com":   {"", 0},
		"vpn example.com":        {"", 0},
		"vpn.example.com:abc":    {"", 0},
		"vpn.example.com\nx=1:2": {"", 0},
	} {
		host, port, err := SplitEndpoint(raw)
		if host != want.host || port != want.port || (err == nil) != (want.host != "") {
			t.Errorf("SplitEndpoint(%q) = %q, %d, %v", raw, host, port, err)
		}
	}
	settings := &domain.AppSettings{TunnelServerEndpoint: "2001:db8::1", TunnelListenPort: 51821}
	if got := domain.TunnelEndpoint(settings); got != "[2001:db8::1]:51821" {
		t.Errorf("endpoint %q", got)
	}
}
