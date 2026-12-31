package relay

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func tcpPair(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, _ := listener.Accept()
		accepted <- conn
	}()
	client, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return client, <-accepted
}

func TestTCPKeepsReplyAfterClientStopsSending(t *testing.T) {
	client, clientSide := tcpPair(t)
	backendSide, backend := tcpPair(t)
	defer client.Close()
	defer backend.Close()
	counter := &Counter{}
	done := make(chan struct{})
	go func() { TCP(clientSide, backendSide, time.Minute, counter); close(done) }()

	_, _ = client.Write([]byte("request"))
	_ = client.(*net.TCPConn).CloseWrite()
	got, err := io.ReadAll(backend)
	if err != nil || string(got) != "request" {
		t.Fatalf("backend got %q, %v", got, err)
	}
	_, _ = backend.Write([]byte("late reply"))
	_ = backend.Close()
	got, err = io.ReadAll(client)
	if err != nil || string(got) != "late reply" {
		t.Fatalf("client got %q, %v", got, err)
	}
	<-done
	if counter.Rx.Load() != 7 || counter.Tx.Load() != 10 {
		t.Fatalf("counted rx=%d tx=%d", counter.Rx.Load(), counter.Tx.Load())
	}
}

func TestTCPOneWayTrafficIsNotIdle(t *testing.T) {
	client, clientSide := tcpPair(t)
	backendSide, backend := tcpPair(t)
	defer client.Close()
	defer backend.Close()
	const idle = 200 * time.Millisecond
	done := make(chan struct{})
	go func() { TCP(clientSide, backendSide, idle, nil); close(done) }()

	buf := make([]byte, 1)
	for i := range 12 {
		if _, err := backend.Write([]byte{'x'}); err != nil {
			t.Fatalf("write %d: %v", i, err)
		}
		_ = client.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := client.Read(buf); err != nil {
			t.Fatalf("download cut off after %d reads: %v", i, err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("idle connection was never closed")
	}
}

func echoUDP(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, maxDatagram)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = conn.WriteTo(append([]byte("echo:"), buf[:n]...), from)
		}
	}()
	return conn.LocalAddr().String()
}

func startUDP(t *testing.T, opts UDPOptions) (*UDP, string) {
	t.Helper()
	socket, err := ListenUDP(":0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(socket.(interface{ LocalAddr() net.Addr }).LocalAddr().String())
	item := NewUDP(socket, opts)
	go func() { _ = item.Serve() }()
	t.Cleanup(func() { _ = item.Close() })
	return item, port
}

func dialTo(address string) func(context.Context) (net.Conn, error) {
	return func(context.Context) (net.Conn, error) { return net.Dial("udp", address) }
}

func exchange(t *testing.T, conn net.Conn, message string) (string, error) {
	t.Helper()
	if _, err := conn.Write([]byte(message)); err != nil {
		return "", err
	}
	buf := make([]byte, 2048)
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	n, err := conn.Read(buf)
	return string(buf[:n]), err
}

func TestUDPRepliesFromTheAddressTheClientUsed(t *testing.T) {
	_, port := startUDP(t, UDPOptions{Dial: dialTo(echoUDP(t))})
	for _, host := range []string{"127.0.0.1", "127.0.0.2", "::1"} {
		conn, err := net.Dial("udp", net.JoinHostPort(host, port))
		if err != nil {
			t.Logf("skip %s: %v", host, err)
			continue
		}
		got, err := exchange(t, conn, "hi")
		_ = conn.Close()
		if err != nil || got != "echo:hi" {
			t.Errorf("%s: got %q, %v", host, got, err)
		}
	}
}

func TestUDPOnIPv4OnlySocket(t *testing.T) {
	socket, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	item := NewUDP(newHostSocket(socket.(*net.UDPConn)), UDPOptions{Dial: dialTo(echoUDP(t))})
	go func() { _ = item.Serve() }()
	t.Cleanup(func() { _ = item.Close() })
	_, port, _ := net.SplitHostPort(socket.LocalAddr().String())
	conn, err := net.Dial("udp", "127.0.0.2:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if got, err := exchange(t, conn, "hi"); err != nil || got != "echo:hi" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestUDPSameClientPortOnAnotherAddress(t *testing.T) {
	_, port := startUDP(t, UDPOptions{Dial: dialTo(echoUDP(t))})
	first, err := net.Dial("udp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	local := first.LocalAddr().(*net.UDPAddr)
	if got, err := exchange(t, first, "one"); err != nil || got != "echo:one" {
		t.Fatalf("first address: got %q, %v", got, err)
	}
	_ = first.Close()
	remote, _ := net.ResolveUDPAddr("udp", "127.0.0.2:"+port)
	second, err := net.DialUDP("udp", local, remote)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if got, err := exchange(t, second, "two"); err != nil || got != "echo:two" {
		t.Fatalf("second address: got %q, %v", got, err)
	}
}

func TestUDPKeepsClientsApartAndLimitsThem(t *testing.T) {
	counter := &Counter{}
	item, port := startUDP(t, UDPOptions{Dial: dialTo(echoUDP(t)), MaxPerSource: 2, Counter: counter})
	conns := make([]net.Conn, 3)
	for i := range conns {
		conn, err := net.Dial("udp", "127.0.0.1:"+port)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conns[i] = conn
	}
	for i, name := range []string{"a", "b"} {
		if got, err := exchange(t, conns[i], name); err != nil || got != "echo:"+name {
			t.Fatalf("client %s got %q, %v", name, got, err)
		}
	}
	if got, err := exchange(t, conns[2], "c"); err == nil {
		t.Fatalf("third session from one source got %q", got)
	}
	if counter.Rx.Load() != 2 || counter.Tx.Load() != 12 {
		t.Fatalf("counted rx=%d tx=%d", counter.Rx.Load(), counter.Tx.Load())
	}
	item.Recheck(func(netip.Addr) bool { return false })
	waitFor(t, "sessions to close", func() bool {
		item.mu.Lock()
		defer item.mu.Unlock()
		return len(item.sessions) == 0 && len(item.perSource) == 0
	})
}

// tunnelConn reports timeouts like connections through the tunnel do.
type tunnelConn struct{ net.Conn }

type tunnelTimeout struct{}

func (tunnelTimeout) Error() string   { return "i/o timeout" }
func (tunnelTimeout) Timeout() bool   { return true }
func (tunnelTimeout) Temporary() bool { return true }

func (c tunnelConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if errors.Is(err, os.ErrDeadlineExceeded) {
		err = &net.OpError{Op: "read", Net: "udp", Err: tunnelTimeout{}}
	}
	return n, err
}

func TestUDPThroughTheTunnelKeepsOneWayTraffic(t *testing.T) {
	const idle = 200 * time.Millisecond
	camera, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer camera.Close()
	var opened atomic.Int32
	_, port := startUDP(t, UDPOptions{
		Idle:   idle,
		OnOpen: func() { opened.Add(1) },
		Dial: func(context.Context) (net.Conn, error) {
			conn, err := net.Dial("udp", camera.LocalAddr().String())
			return tunnelConn{conn}, err
		},
	})
	conn, err := net.Dial("udp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	buf := make([]byte, 16)
	for i := range 12 {
		_, _ = conn.Write([]byte("frame"))
		_ = camera.SetReadDeadline(time.Now().Add(time.Second))
		_, from, err := camera.ReadFrom(buf)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			_, _ = camera.WriteTo([]byte("ok"), from)
		}
		time.Sleep(idle / 4)
	}
	if opened.Load() != 1 {
		t.Fatalf("the stream was cut %d times", opened.Load()-1)
	}
}

func TestUDPDropsDeniedAndUnrepliedSources(t *testing.T) {
	silent, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	var denied atomic.Bool
	item, port := startUDP(t, UDPOptions{
		Dial:      dialTo(silent.LocalAddr().String()),
		Allow:     func(netip.Addr) bool { return !denied.Load() },
		Unreplied: 100 * time.Millisecond,
	})
	conn, err := net.Dial("udp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	count := func() int {
		item.mu.Lock()
		defer item.mu.Unlock()
		return len(item.sessions)
	}
	_, _ = conn.Write([]byte("x"))
	waitFor(t, "session to open", func() bool { return count() == 1 })
	waitFor(t, "unreplied session to expire", func() bool { return count() == 0 })
	denied.Store(true)
	_, _ = conn.Write([]byte("x"))
	time.Sleep(50 * time.Millisecond)
	if count() != 0 {
		t.Fatal("denied source got a session")
	}
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestProxyV2Header(t *testing.T) {
	got := ProxyV2Header(netip.MustParseAddrPort("203.0.113.7:51000"), netip.MustParseAddrPort("[::ffff:192.0.2.1]:25565"))
	want, _ := hex.DecodeString("0d0a0d0a000d0a515549540a" + "2111000c" + "cb007107" + "c0000201" + "c738" + "63dd")
	if !bytes.Equal(got, want) {
		t.Fatalf("ipv4 header\n got %x\nwant %x", got, want)
	}
	got = ProxyV2Header(netip.MustParseAddrPort("[2001:db8::1]:1"), netip.MustParseAddrPort("[2001:db8::2]:2"))
	if len(got) != 16+36 || !strings.HasPrefix(hex.EncodeToString(got[12:]), "21210024") {
		t.Fatalf("ipv6 header %x", got)
	}
}

func TestProxyV1Header(t *testing.T) {
	for _, tc := range []struct{ src, dst, want string }{
		{"203.0.113.7:51000", "[::ffff:192.0.2.1]:25565", "PROXY TCP4 203.0.113.7 192.0.2.1 51000 25565\r\n"},
		{"[2001:db8::1]:1", "[2001:db8::2]:2", "PROXY TCP6 2001:db8::1 2001:db8::2 1 2\r\n"},
		{"[2001:db8::1]:1", "192.0.2.1:2", "PROXY TCP6 2001:db8::1 ::ffff:192.0.2.1 1 2\r\n"},
	} {
		if got := ProxyHeader(1, netip.MustParseAddrPort(tc.src), netip.MustParseAddrPort(tc.dst)); string(got) != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
