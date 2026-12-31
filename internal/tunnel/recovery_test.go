package tunnel

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"runtime"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestTooSmallNetworkIsRefusedBeforeAnythingMoves(t *testing.T) {
	nodes := make([]*domain.Node, 0, 4)
	for i, ip := range []string{"10.42.0.2", "10.42.0.3", "10.42.0.4", "10.42.0.5"} {
		nodes = append(nodes, &domain.Node{ID: uint(i + 1), WGTunnelIP: ip})
	}
	manager, repo, clients := newSettingsManager(t, nodes...)
	clients.clients = []domain.Client{{ID: 1, WGTunnelIP: "10.42.0.6"}, {ID: 2, WGTunnelIP: "10.42.0.7"}}
	ctx := context.Background()
	if _, err := manager.UpdateSettings(ctx, SettingsChange{Enabled: new(true), Endpoint: new("hub.example.com")}); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.UpdateSettings(ctx, SettingsChange{CIDR: new("10.77.0.0/29")}); settingCode(err) != "tunnel_network_small" {
		t.Fatalf("got %v", err)
	}
	node, _ := manager.nodes.GetByID(ctx, 1)
	if repo.settings.TunnelCIDR != "10.42.0.0/16" || node.WGTunnelIP != "10.42.0.2" {
		t.Fatalf("network %s, node %s", repo.settings.TunnelCIDR, node.WGTunnelIP)
	}
}

func TestSyncOntoATakenPortKeepsTheTunnelUp(t *testing.T) {
	manager, repo, _ := newSettingsManager(t)
	ctx := context.Background()
	if _, err := manager.UpdateSettings(ctx, SettingsChange{Enabled: new(true), Endpoint: new("hub.example.com")}); err != nil {
		t.Fatal(err)
	}
	taken, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	running := manager.Server().device
	repo.settings.TunnelListenPort = taken.LocalAddr().(*net.UDPAddr).Port
	if err := manager.Sync(ctx); settingCode(err) != "tunnel_port_in_use" {
		t.Fatalf("got %v", err)
	}
	if manager.Server().device != running {
		t.Fatal("every connection was cut although the port cannot be used")
	}
}

func TestStoppedTunnelLeavesNothingBehind(t *testing.T) {
	cycle := func() {
		dev, stack, err := CreateNetStack([]netip.Addr{netip.MustParseAddr("10.42.0.2")}, DefaultMTU)
		if err != nil {
			t.Fatal(err)
		}
		listener, err := stack.ListenTCP(ControlPort)
		if err != nil {
			t.Fatal(err)
		}
		go ServeControl(listener, func(netip.Addr) bool { return true }, func(string) {})
		time.Sleep(5 * time.Millisecond)
		_ = dev.Close()
	}
	cycle()
	time.Sleep(200 * time.Millisecond)
	before := runtime.NumGoroutine()
	for range 10 {
		cycle()
	}
	for deadline := time.Now().Add(3 * time.Second); runtime.NumGoroutine() > before+3; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines grew to %d", before, runtime.NumGoroutine())
		}
	}
}

// flakyNodes fails like a database: when asked to, or when the caller is gone.
type flakyNodes struct {
	*stubNodeRepo
	failOn uint
}

func (r *flakyNodes) Update(ctx context.Context, node *domain.Node) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.failOn != 0 && node.ID == r.failOn && node.WGTunnelIP != "10.42.0.3" {
		return errors.New("disk full")
	}
	return r.stubNodeRepo.Update(ctx, node)
}

func TestMovingTheNetworkHappensCompletelyOrNotAtAll(t *testing.T) {
	manager, repo, _ := newSettingsManager(t)
	nodes := &flakyNodes{stubNodeRepo: newStubNodeRepo(&domain.Node{ID: 1, WGTunnelIP: "10.42.0.2"}, &domain.Node{ID: 2, WGTunnelIP: "10.42.0.3"}), failOn: 2}
	manager.nodes = nodes
	if _, err := manager.UpdateSettings(context.Background(), SettingsChange{Enabled: new(true), Endpoint: new("hub.example.com")}); err != nil {
		t.Fatal(err)
	}
	expect := func(network, first, second string) {
		t.Helper()
		one, _ := nodes.GetByID(context.Background(), 1)
		two, _ := nodes.GetByID(context.Background(), 2)
		if repo.settings.TunnelCIDR != network || one.WGTunnelIP != first || two.WGTunnelIP != second {
			t.Fatalf("network %s, nodes %s and %s", repo.settings.TunnelCIDR, one.WGTunnelIP, two.WGTunnelIP)
		}
	}
	if _, err := manager.UpdateSettings(context.Background(), SettingsChange{CIDR: new("10.77.0.0/24")}); err == nil {
		t.Fatal("the failure was swallowed")
	}
	expect("10.42.0.0/16", "10.42.0.2", "10.42.0.3")

	nodes.failOn = 0
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := manager.UpdateSettings(gone, SettingsChange{CIDR: new("10.77.0.0/24")}); err != nil {
		t.Fatalf("a closed browser stopped the change: %v", err)
	}
	expect("10.77.0.0/24", "10.77.0.2", "10.77.0.3")
}
