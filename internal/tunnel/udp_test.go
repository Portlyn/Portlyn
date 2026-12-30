package tunnel

import (
	"bytes"
	"context"
	"net/netip"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/device"

	"portlyn/internal/domain"
)

func TestUDPBetweenHubAndNode(t *testing.T) {
	hubKeys, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	nodeKeys, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	hub := NewServer(ServerOptions{MTU: 1420, LogLevel: device.LogLevelSilent})
	if err := hub.Start(context.Background(), &domain.AppSettings{
		TunnelEnabled:          true,
		TunnelServerPrivateKey: hubKeys.PrivateKey,
		TunnelListenPort:       51896,
		TunnelCIDR:             "10.98.0.0/24",
		TunnelServerTunnelIP:   "10.98.0.1",
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Stop)
	if err := hub.ApplyPeerSpecs([]PeerSpec{{PublicKey: nodeKeys.PublicKey, AllowedIPs: []string{"10.98.0.2/32"}}}); err != nil {
		t.Fatal(err)
	}
	node := NewClient(ClientOptions{
		PrivateKey:      nodeKeys.PrivateKey,
		ServerPublicKey: hubKeys.PublicKey,
		ServerEndpoint:  "127.0.0.1:51896",
		TunnelIP:        netip.MustParseAddr("10.98.0.2"),
		AllowedIPs:      []string{"10.98.0.0/24"},
		Keepalive:       5,
	})
	if err := node.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(node.Stop)

	socket, err := node.ListenUDP(60001)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	sources := make(chan string, 64)
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := socket.ReadFrom(buf)
			if err != nil {
				return
			}
			sources <- from.String()
			_, _ = socket.WriteTo(buf[:n], from)
		}
	}()

	conn, err := hub.DialContext(context.Background(), "udp", "10.98.0.2:60001")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Larger than the tunnel MTU, so it has to survive fragmentation.
	message := bytes.Repeat([]byte("portlyn!"), 400)
	buf := make([]byte, 65535)
	deadline := time.Now().Add(15 * time.Second)
	for {
		_, _ = conn.Write(message)
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, err := conn.Read(buf)
		if err == nil {
			if !bytes.Equal(buf[:n], message) {
				t.Fatalf("got %d bytes back, want %d", n, len(message))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no reply through the tunnel: %v", err)
		}
	}
	if source := netip.MustParseAddrPort(<-sources); source.Addr() != netip.MustParseAddr("10.98.0.1") {
		t.Fatalf("node saw %s instead of the hub", source)
	}
}
