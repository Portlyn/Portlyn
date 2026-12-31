package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"

	"golang.zx2c4.com/wireguard/device"

	"portlyn/internal/domain"
	"portlyn/internal/tunnel"
	"portlyn/internal/wake"
)

func TestANodeCannotSendTheHubToOtherNodes(t *testing.T) {
	var reached atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Store(true)
		_, _ = w.Write([]byte(`{"same_network":true}`))
	}))
	defer other.Close()
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://10.42.0.3:9/wake", http.StatusTemporaryRedirect)
	}))
	defer node.Close()
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		server := other
		if address == "10.42.0.2:9" {
			server = node
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}
	if _, err := askNodeOver(t.Context(), dial, domain.Node{WGTunnelIP: "10.42.0.2"}, "/wake", wake.Order{}); err == nil || reached.Load() {
		t.Fatalf("%v, reached %v", err, reached.Load())
	}
}

// connectNode puts an agent on the other end of a tunnel.
func (f *targetsFixture) connectNode(handler http.Handler) {
	f.t.Helper()
	free, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		f.t.Fatal(err)
	}
	port := free.LocalAddr().(*net.UDPAddr).Port
	_ = free.Close()
	hub, err := tunnel.GenerateKeyPair()
	if err != nil {
		f.t.Fatal(err)
	}
	agent, err := tunnel.GenerateKeyPair()
	if err != nil {
		f.t.Fatal(err)
	}
	server := tunnel.NewServer(tunnel.ServerOptions{LogLevel: device.LogLevelSilent})
	if err := server.Start(f.t.Context(), &domain.AppSettings{TunnelEnabled: true, TunnelServerPrivateKey: hub.PrivateKey, TunnelServerPublicKey: hub.PublicKey, TunnelListenPort: port, TunnelCIDR: "10.42.0.0/24", TunnelServerTunnelIP: "10.42.0.1"}); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(server.Stop)
	if err := server.ApplyPeers([]domain.Node{{ID: f.node.ID, WGPublicKey: agent.PublicKey, WGTunnelIP: f.node.WGTunnelIP, WGAllowedIPs: f.node.WGTunnelIP + "/32"}}); err != nil {
		f.t.Fatal(err)
	}
	client := tunnel.NewClient(tunnel.ClientOptions{PrivateKey: agent.PrivateKey, ServerPublicKey: hub.PublicKey, ServerEndpoint: fmt.Sprintf("127.0.0.1:%d", port), TunnelIP: netip.MustParseAddr(f.node.WGTunnelIP), AllowedIPs: []string{"10.42.0.0/24"}, LogLevel: device.LogLevelSilent})
	if err := client.Start(f.t.Context()); err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(client.Stop)
	listener, err := client.ListenTCP(domain.NodeWakePort)
	if err != nil {
		f.t.Fatal(err)
	}
	go func() { _ = http.Serve(listener, handler) }()
	f.tunnel = tunnel.NewManager(f.nodes, f.clients, f.appSettings)
	f.tunnel.AttachServer(server)
}

func TestAPacketOfTheNodeCountsWhenTheHubCannotSend(t *testing.T) {
	f := newTargetsFixture(t)
	var packets atomic.Int32
	f.connectNode(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		packets.Add(1)
		_ = json.NewEncoder(w).Encode(wake.Answer{})
	}))
	f.wakeSender = func(context.Context, wake.Order) (wake.Answer, error) { return wake.Answer{}, wake.ErrNoNetwork }
	item := f.service([]domain.ServiceTarget{{URL: "http://192.0.2.1", NodeID: &f.node.ID, MAC: "00:11:22:33:44:55"}}, func(item *domain.Service) { item.NodeID = &f.node.ID })
	path := fmt.Sprintf("/api/v1/services/%d/targets/%d/wake", item.ID, item.Targets[0].ID)
	f.call(http.MethodPost, path, "", 200)
	f.call(http.MethodPost, path, "", 429)
	if packets.Load() != 1 {
		t.Fatalf("%d packets", packets.Load())
	}
}
