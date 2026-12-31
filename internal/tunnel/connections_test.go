package tunnel

import (
	"context"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"portlyn/internal/domain"
)

// connected returns a hub with a peer that has a connection open, and a channel
// that closes when the hub notices the end of it.
func connected(t *testing.T) (*Server, *Client, <-chan struct{}) {
	t.Helper()
	hubKeys, phoneKeys := mustKeyPair(t), mustKeyPair(t)
	port := freeUDPPort(t)
	hub := startHub(t, hubKeys, port)
	// Below 500 ms a peer leaves most questions unanswered, nine in a row end the connection.
	hub.net.keepalive = 200 * time.Millisecond
	started, ended := make(chan struct{}), make(chan struct{})
	if err := hub.Offer(HubServices{TCP: map[int]func(net.Listener){80: func(listener net.Listener) {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		close(started)
		_, _ = io.Copy(io.Discard, conn)
		close(ended)
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := hub.ApplyPeerSpecs([]PeerSpec{{PublicKey: phoneKeys.PublicKey, AllowedIPs: []string{"10.42.0.2/32"}}}); err != nil {
		t.Fatal(err)
	}
	phone := NewClient(ClientOptions{
		PrivateKey: phoneKeys.PrivateKey, ServerPublicKey: hubKeys.PublicKey, ServerEndpoint: netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(port)).String(),
		TunnelIP: netip.MustParseAddr("10.42.0.2"), AllowedIPs: []string{"10.42.0.1/32"},
	})
	if err := phone.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(phone.Stop)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := phone.net.DialContext(ctx, "tcp", "10.42.0.1:80")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	<-started
	select {
	case <-ended:
		t.Fatal("a quiet connection was closed")
	case <-time.After(3 * time.Second):
	}
	return hub, phone, ended
}

func TestOpenConnectionsEndWithTheirPeer(t *testing.T) {
	for name, end := range map[string]func(*Server, *Client) error{
		"removed":        func(hub *Server, _ *Client) error { return hub.ApplyPeerSpecs(nil) },
		"out of reach":   func(_ *Server, phone *Client) error { phone.Stop(); return nil },
		"tunnel stopped": func(hub *Server, _ *Client) error { return hub.Apply(&domain.AppSettings{}) },
	} {
		t.Run(name, func(t *testing.T) {
			hub, phone, ended := connected(t)
			if err := end(hub, phone); err != nil {
				t.Fatal(err)
			}
			// Asking whether the other side is there takes almost two seconds.
			limit := time.Second
			if name == "out of reach" {
				limit = 5 * time.Second
			}
			select {
			case <-ended:
			case <-time.After(limit):
				t.Fatal("the connection stays open")
			}
		})
	}
}

func TestAddressOfTwoPeersIsNobody(t *testing.T) {
	hub := &Server{started: true, peers: map[string]PeerSpec{
		"a": {PublicKey: "phone", AllowedIPs: []string{"10.42.0.2/32"}},
		"b": {PublicKey: "other", AllowedIPs: []string{"10.42.0.2/32"}},
	}}
	if key, ok := hub.PeerAt(netip.MustParseAddr("10.42.0.2")); ok {
		t.Fatalf("counts as %s", key)
	}
}
