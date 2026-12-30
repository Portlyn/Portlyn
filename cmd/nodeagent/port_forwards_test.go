package main

import (
	"net"
	"testing"
	"time"
)

type hostClient struct {
	fakeClient
	udp map[int]net.PacketConn
}

func (c *hostClient) ListenUDP(port int) (net.PacketConn, error) {
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err == nil {
		c.udp[port] = conn
	}
	return conn, err
}

func TestPortForwardsRelayUDPOnlyFromHub(t *testing.T) {
	game, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer game.Close()
	go func() {
		buf := make([]byte, 64)
		for {
			n, from, err := game.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = game.WriteTo(append([]byte("pong "), buf[:n]...), from)
		}
	}()

	client := &hostClient{udp: map[int]net.PacketConn{}}
	peers := &peerPolicy{}
	peers.setHub("10.42.0.1")
	ports := newPortForwards(client, peers)
	defer ports.stop()
	ports.reconcile([]portForwardSpec{{Protocol: "udp", ListenPort: 60001, LocalAddr: game.LocalAddr().String()}})

	ask := func() (string, error) {
		conn, err := net.Dial("udp", client.udp[60001].LocalAddr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("hi"))
		_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		buf := make([]byte, 64)
		n, err := conn.Read(buf)
		return string(buf[:n]), err
	}
	if got, err := ask(); err == nil {
		t.Fatalf("source other than the hub got %q", got)
	}
	peers.setHub("127.0.0.1")
	if got, err := ask(); err != nil || got != "pong hi" {
		t.Fatalf("hub got %q, %v", got, err)
	}

	ports.reconcile([]portForwardSpec{{Protocol: "sctp", ListenPort: 60002, LocalAddr: "127.0.0.1:1"}})
	if len(ports.active) != 0 {
		t.Fatalf("still active: %+v", ports.active)
	}
	if got, err := ask(); err == nil {
		t.Fatalf("removed forward still answers with %q", got)
	}
}
