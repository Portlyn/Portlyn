package tunnel

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
)

// link stands between node and hub and behaves like an internet line.
type link struct {
	delay     time.Duration
	loss      float64
	outage    time.Duration // drops everything this long, once a second
	perSecond int           // bytes, with a queue of 50 ms
	maxPacket int
}

type delayed struct {
	due    time.Time
	packet []byte
}

// open returns the address the node dials instead of the hub.
func (l link) open(tb testing.TB, hubPort int) string {
	tb.Helper()
	outside, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		tb.Fatal(err)
	}
	inside, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: hubPort})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _, _ = outside.Close(), inside.Close() })
	for _, conn := range []*net.UDPConn{outside, inside} {
		_, _ = conn.SetReadBuffer(8<<20), conn.SetWriteBuffer(8<<20)
	}
	node := make(chan netip.AddrPort, 1)
	up, down := make(chan delayed, 1<<16), make(chan delayed, 1<<16)
	go func() {
		known := false
		l.receive(up, 1, func(buf []byte) (int, error) {
			n, from, err := outside.ReadFromUDPAddrPort(buf)
			if err == nil && !known {
				known = true
				node <- from
			}
			return n, err
		})
	}()
	go l.receive(down, 2, inside.Read)
	go deliver(up, func(packet []byte) { _, _ = inside.Write(packet) })
	go func() {
		to := <-node
		deliver(down, func(packet []byte) { _, _ = outside.WriteToUDPAddrPort(packet, to) })
	}()
	return outside.LocalAddr().String()
}

func (l link) receive(queue chan<- delayed, seed uint64, read func([]byte) (int, error)) {
	defer close(queue)
	random := rand.New(rand.NewPCG(seed, seed))
	buf := make([]byte, 65535)
	start, free := time.Now(), time.Now()
	for {
		n, err := read(buf)
		if err != nil {
			return
		}
		now := time.Now()
		down := l.outage > 0 && now.Sub(start) > time.Second && now.Sub(start)%time.Second < l.outage
		if down || random.Float64() < l.loss || (l.maxPacket > 0 && n+28 > l.maxPacket) {
			continue
		}
		if l.perSecond > 0 {
			if free.Before(now) {
				free = now
			}
			if free.Sub(now) > 50*time.Millisecond {
				continue
			}
			free = free.Add(time.Duration(n) * time.Second / time.Duration(l.perSecond))
			now = free
		}
		queue <- delayed{due: now.Add(l.delay), packet: append([]byte(nil), buf[:n]...)}
	}
}

func deliver(queue <-chan delayed, write func([]byte)) {
	for item := range queue {
		time.Sleep(time.Until(item.due))
		write(item.packet)
	}
}

func (l link) connect(tb testing.TB) (hubSide, nodeSide net.Conn) {
	return l.connectOver(tb, "tcp")
}

// connectOver opens a connection from the hub to the node.
func (l link) connectOver(tb testing.TB, network string) (hubSide, nodeSide net.Conn) {
	tb.Helper()
	hub, node := l.start(tb)
	var err error
	if network == "udp" {
		hubAddr := tcpip.FullAddress{NIC: nicID, Addr: hub.net.listenAddr, Port: 9001}
		nodeAddr := tcpip.FullAddress{NIC: nicID, Addr: node.net.listenAddr, Port: 9000}
		if hubSide, err = gonet.DialUDP(hub.net.stack, &hubAddr, &nodeAddr, ipv4.ProtocolNumber); err != nil {
			tb.Fatal(err)
		}
		if nodeSide, err = gonet.DialUDP(node.net.stack, &nodeAddr, &hubAddr, ipv4.ProtocolNumber); err != nil {
			tb.Fatal(err)
		}
		return hubSide, nodeSide
	}
	listener, err := node.ListenTCP(9000)
	if err != nil {
		tb.Fatal(err)
	}
	accepted := make(chan net.Conn, 1)
	go func() {
		if conn, err := listener.Accept(); err == nil {
			accepted <- conn
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	hubSide, err = hub.DialContext(ctx, "tcp", "10.42.0.2:9000")
	if err != nil {
		tb.Fatal(err)
	}
	nodeSide = <-accepted
	tb.Cleanup(func() { _, _ = hubSide.Close(), nodeSide.Close() })
	return hubSide, nodeSide
}

// start connects a hub and a node with the link between them.
func (l link) start(tb testing.TB) (*Server, *Client) {
	tb.Helper()
	hubKeys, nodeKeys := mustKeyPair(tb), mustKeyPair(tb)
	port := freeUDPPort(tb)
	hub := startHub(tb, hubKeys, port)
	if err := hub.ApplyPeerSpecs([]PeerSpec{{PublicKey: nodeKeys.PublicKey, AllowedIPs: []string{"10.42.0.2/32"}}}); err != nil {
		tb.Fatal(err)
	}
	endpoint := fmt.Sprintf("127.0.0.1:%d", port)
	if l != (link{}) {
		endpoint = l.open(tb, port)
	}
	node := NewClient(ClientOptions{
		PrivateKey: nodeKeys.PrivateKey, ServerPublicKey: hubKeys.PublicKey, ServerEndpoint: endpoint,
		TunnelIP: netip.MustParseAddr("10.42.0.2"), AllowedIPs: []string{"10.42.0.0/16"},
	})
	if err := node.Start(context.Background()); err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(node.Stop)
	waitForHandshake(tb, hub, nodeKeys.PublicKey)
	return hub, node
}
