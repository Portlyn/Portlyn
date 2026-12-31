package tunnel

import (
	"context"
	"net"
	"net/netip"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func startHub(t testing.TB, keys KeyPair, port int) *Server {
	t.Helper()
	hub := NewServer(ServerOptions{})
	err := hub.Start(context.Background(), &domain.AppSettings{
		TunnelEnabled: true, TunnelServerPrivateKey: keys.PrivateKey, TunnelServerTunnelIP: "10.42.0.1", TunnelCIDR: "10.42.0.0/16", TunnelListenPort: port,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Stop)
	return hub
}

func waitForHandshake(t testing.TB, hub *Server, publicKey string) time.Time {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if at := hub.PeerHandshakes()[publicKey]; !at.IsZero() {
			return at
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no handshake")
	return time.Time{}
}

func freeUDPPort(t testing.TB) int {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func TestTunnelsSurviveChangesAndHubRestarts(t *testing.T) {
	hubKeys, nodeKeys, otherKeys := mustKeyPair(t), mustKeyPair(t), mustKeyPair(t)
	port := freeUDPPort(t)
	node := PeerSpec{PublicKey: nodeKeys.PublicKey, AllowedIPs: []string{"10.42.0.2/32"}}
	other := PeerSpec{PublicKey: otherKeys.PublicKey, AllowedIPs: []string{"10.42.0.3/32"}}

	hub := startHub(t, hubKeys, port)
	if err := hub.ApplyPeerSpecs([]PeerSpec{node}); err != nil {
		t.Fatal(err)
	}
	client := NewClient(ClientOptions{
		PrivateKey: nodeKeys.PrivateKey, ServerPublicKey: hubKeys.PublicKey, ServerEndpoint: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)).String(),
		TunnelIP: netip.MustParseAddr("10.42.0.2"), AllowedIPs: []string{"10.42.0.0/16"}, Keepalive: 1,
	})
	client.silence = 600 * time.Millisecond
	if err := client.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Stop)
	waitForHandshake(t, hub, nodeKeys.PublicKey)

	if err := hub.ApplyPeerSpecs([]PeerSpec{node, other}); err != nil {
		t.Fatal(err)
	}
	if hub.PeerHandshakes()[nodeKeys.PublicKey].IsZero() {
		t.Fatal("adding a peer ended the session of another one")
	}
	if err := hub.ApplyPeerSpecs([]PeerSpec{other}); err != nil {
		t.Fatal(err)
	}
	if _, known := hub.PeerHandshakes()[nodeKeys.PublicKey]; known {
		t.Fatal("a removed peer is still allowed in")
	}

	hub.Stop()
	restarted := startHub(t, hubKeys, port)
	if err := restarted.ApplyPeerSpecs([]PeerSpec{node, other}); err != nil {
		t.Fatal(err)
	}
	waitForHandshake(t, restarted, nodeKeys.PublicKey)
}

func mustKeyPair(t testing.TB) KeyPair {
	t.Helper()
	keys, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return keys
}
