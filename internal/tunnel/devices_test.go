package tunnel

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"

	"portlyn/internal/domain"
)

func newDeviceManager(t *testing.T) (*Manager, *stubNodeRepo, *fakeClientRepo) {
	t.Helper()
	nodes := newStubNodeRepo(
		&domain.Node{ID: 1, Name: "home", WGPublicKey: "home", WGTunnelIP: "10.42.0.2", AdvertisedSubnets: "192.168.1.0/24,192.168.5.0/24"},
		&domain.Node{ID: 2, Name: "office", WGPublicKey: "office", WGTunnelIP: "10.42.0.3", AdvertisedSubnets: "192.168.1.0/24,10.9.0.0/16"},
	)
	clients := &fakeClientRepo{}
	return NewManager(nodes, clients, &stubSettingsRepo{settings: &domain.AppSettings{
		TunnelEnabled: true, TunnelServerPublicKey: "hub", TunnelServerEndpoint: "hub.example.com", TunnelCIDR: "10.42.0.0/16", TunnelServerTunnelIP: "10.42.0.1",
	}}), nodes, clients
}

func mayReach(t *testing.T, manager *Manager, from, to string) bool {
	t.Helper()
	rules, err := manager.BuildForwardRules(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{}
	server.SetForwardRules(rules)
	return server.forwardAllowed(Flow{Src: netip.MustParseAddr(from), Dst: netip.MustParseAddr(to)})
}

func TestDeviceReachesOnlyChosenNetworks(t *testing.T) {
	manager, _, clients := newDeviceManager(t)
	ctx := context.Background()
	if _, _, err := manager.ProvisionClient(ctx, "Phone", "", DeviceAccess{NodeIDs: []uint{1}, Networks: []string{"10.9.0.0/16"}}); !errors.Is(err, ErrNetworkNotOffered) {
		t.Fatalf("a network of another node was accepted: %v", err)
	}
	bundle, client, err := manager.ProvisionClient(ctx, "Phone", "", DeviceAccess{NodeIDs: []uint{1}, Networks: []string{"192.168.5.0/24"}})
	if err != nil {
		t.Fatal(err)
	}
	clients.clients[0].ID = 1
	if !slices.Equal(bundle.AllowedIPs, []string{"192.168.5.0/24", "10.42.0.1/32"}) {
		t.Fatalf("config has %v", bundle.AllowedIPs)
	}
	if !mayReach(t, manager, client.WGTunnelIP, "192.168.5.7") || mayReach(t, manager, client.WGTunnelIP, "192.168.1.7") {
		t.Fatal("the device does not reach exactly the chosen network")
	}

	updated, err := manager.UpdateClient(ctx, 1, DeviceChange{Name: new("Phone Lena"), Access: &DeviceAccess{NodeIDs: []uint{1}, Networks: []string{}}})
	if err != nil || updated.Name != "Phone Lena" || updated.WGPublicKey != client.WGPublicKey {
		t.Fatalf("update changed more than it should: %+v, %v", updated, err)
	}
	if !mayReach(t, manager, client.WGTunnelIP, "192.168.1.7") {
		t.Fatal("the device was not allowed into the added network")
	}
	list := []domain.Client{*updated}
	if err := manager.MarkOutdated(ctx, list); err != nil || !list[0].Outdated {
		t.Fatalf("the config lacks a network but is not marked, %v", err)
	}
	bundle, rotated, err := manager.RotateClient(ctx, 1)
	if err != nil || !slices.Equal(bundle.AllowedIPs, []string{"192.168.1.0/24", "192.168.5.0/24", "10.42.0.1/32"}) {
		t.Fatalf("new config has %v, %v", bundle, err)
	}
	narrowed, err := manager.UpdateClient(ctx, 1, DeviceChange{Access: &DeviceAccess{NodeIDs: []uint{1}, Networks: []string{"192.168.1.0/24"}}})
	if err != nil || narrowed.WGPublicKey != rotated.WGPublicKey {
		t.Fatal(err)
	}
	list = []domain.Client{*narrowed}
	if err := manager.MarkOutdated(ctx, list); err != nil || list[0].Outdated {
		t.Fatalf("taking a network away needs no new config, %v", err)
	}
	if mayReach(t, manager, client.WGTunnelIP, "192.168.5.7") {
		t.Fatal("the device still reaches the network that was taken away")
	}
}

func TestDevicesFollowTheEndpoint(t *testing.T) {
	manager, _, clients := newDeviceManager(t)
	ctx := context.Background()
	if _, _, err := manager.ProvisionClient(ctx, "Phone", "", DeviceAccess{NodeIDs: []uint{1}}); err != nil {
		t.Fatal(err)
	}
	clients.clients = append(clients.clients, domain.Client{ID: 9, Name: "from before", WGPublicKey: "old", WGTunnelIP: "10.42.0.9", WGAllowedIPs: "192.168.1.0/24,192.168.5.0/24", AllowedNodeIDs: "1"})
	if _, err := manager.UpdateSettings(ctx, SettingsChange{Endpoint: new("new.example.com")}); err != nil {
		t.Fatal(err)
	}
	if err := manager.MarkOutdated(ctx, clients.clients); err != nil {
		t.Fatal(err)
	}
	if !clients.clients[0].Outdated || clients.clients[1].Outdated {
		t.Fatalf("outdated: %v, unknown: %v", clients.clients[0].Outdated, clients.clients[1].Outdated)
	}
}

func TestFirstNodeKeepsASharedNetwork(t *testing.T) {
	manager, _, _ := newDeviceManager(t)
	for range 5 {
		specs, err := manager.BuildPeerSpecs(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range specs {
			has := slices.Contains(spec.AllowedIPs, "192.168.1.0/24")
			if has != (spec.PublicKey == "home") {
				t.Fatalf("%s has %v", spec.PublicKey, spec.AllowedIPs)
			}
		}
	}
}
