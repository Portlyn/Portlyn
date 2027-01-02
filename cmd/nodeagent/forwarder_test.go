package main

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

type fakeListener struct {
	closed bool
}

func (f *fakeListener) Accept() (net.Conn, error) { return nil, net.ErrClosed }
func (f *fakeListener) Close() error              { f.closed = true; return nil }
func (f *fakeListener) Addr() net.Addr            { return &net.TCPAddr{} }

type fakeClient struct {
	mu      sync.Mutex
	opened  []int
	makeErr bool
}

func (c *fakeClient) ListenTCP(port int) (net.Listener, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.makeErr {
		return nil, net.ErrClosed
	}
	c.opened = append(c.opened, port)
	return &fakeListener{}, nil
}

func TestForwarderReconcileAddsAndRemoves(t *testing.T) {
	client := &fakeClient{}
	f := newForwarder(client, &peerPolicy{})

	f.reconcile([]targetSpec{
		{ListenPort: 3000, LocalAddr: "127.0.0.1:3000"},
		{ListenPort: 8080, LocalAddr: "127.0.0.1:8080"},
	})
	if got := len(f.listeners); got != 2 {
		t.Fatalf("expected 2 listeners, got %d", got)
	}

	ln3000 := f.listeners[3000].listener.(*fakeListener)

	f.reconcile([]targetSpec{
		{ListenPort: 3000, LocalAddr: "127.0.0.1:3000"},
	})
	if got := len(f.listeners); got != 1 {
		t.Fatalf("expected 1 listener after removal, got %d", got)
	}
	if _, ok := f.listeners[8080]; ok {
		t.Fatal("expected port 8080 listener to be removed")
	}
	if ln3000.closed {
		t.Fatal("unchanged listener on 3000 should not be closed")
	}
}

func TestForwarderReconcileKeepsTheTunnelPortWhenTheLocalAddrChanges(t *testing.T) {
	client := &fakeClient{}
	f := newForwarder(client, &peerPolicy{})

	f.reconcile([]targetSpec{{ListenPort: 3000, LocalAddr: "127.0.0.1:3000"}})
	first := f.listeners[3000].listener.(*fakeListener)

	f.reconcile([]targetSpec{{ListenPort: 3000, LocalAddr: "127.0.0.1:4000"}})
	if first.closed || len(client.opened) != 1 {
		t.Fatal("a tunnel port that was just closed cannot be opened again right away")
	}
	if got := f.listeners[3000].target(); got != "127.0.0.1:4000" {
		t.Fatalf("expected updated local addr, got %s", got)
	}
}

type localClient struct{}

func (localClient) ListenTCP(port int) (net.Listener, error) {
	return net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
}

func TestForwarderLeavesTheOldTargetOnOpenConnections(t *testing.T) {
	backend := func(name string) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, name) }))
		t.Cleanup(server.Close)
		return server.Listener.Addr().String()
	}
	before, after := backend("before"), backend("after")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	free.Close()

	peers := &peerPolicy{}
	peers.setHub("127.0.0.1")
	f := newForwarder(localClient{}, peers)
	defer f.stop()
	client := &http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}
	get := func() string {
		t.Helper()
		resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return string(raw)
	}
	f.reconcile([]targetSpec{{ListenPort: port, LocalAddr: before}})
	if got := get(); got != "before" {
		t.Fatal(got)
	}
	f.reconcile([]targetSpec{{ListenPort: port, LocalAddr: after}})
	if got := get(); got != "after" {
		t.Fatalf("the kept connection still leads to %q", got)
	}
}

func TestForwarderReconcileSkipsInvalid(t *testing.T) {
	client := &fakeClient{}
	f := newForwarder(client, &peerPolicy{})
	f.reconcile([]targetSpec{
		{ListenPort: 0, LocalAddr: "127.0.0.1:3000"},
		{ListenPort: 3000, LocalAddr: ""},
	})
	if got := len(f.listeners); got != 0 {
		t.Fatalf("expected no listeners for invalid targets, got %d", got)
	}
}

func TestForwarderKeepsOneWayTransfers(t *testing.T) {
	const idle = 200 * time.Millisecond
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	go func() {
		conn, err := target.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		for range 12 {
			_, _ = conn.Write([]byte{'x'})
			time.Sleep(idle / 4)
		}
	}()
	visitor, tunnelSide := net.Pipe()
	go handleConn(tunnelSide, target.Addr().String(), idle)
	if got, err := io.ReadAll(visitor); err != nil || len(got) != 12 {
		t.Fatalf("download cut after %d of 12 bytes, %v", len(got), err)
	}
}
