package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A machine that changes its address leaves connections behind that nobody
// answers and nobody closes.
func TestHubIsFoundAgainAfterADeadConnection(t *testing.T) {
	hub := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "{}")
	}))
	hub.EnableHTTP2 = true
	hub.StartTLS()
	defer hub.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var generation atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go relayUntil(conn, hub.Listener.Addr().String(), generation.Load(), &generation)
		}
	}()

	client := &hubClient{
		http: &http.Client{Timeout: 300 * time.Millisecond, Transport: hubTransport(hub.Client().Transport.(*http.Transport).TLSClientConfig)},
		api:  "https://" + listener.Addr().String(),
	}
	call := func() error {
		_, err := client.targets(context.Background(), &agentState{NodeID: 1})
		return err
	}
	if err := call(); err != nil {
		t.Fatal(err)
	}
	generation.Add(1)
	if err := call(); err == nil {
		t.Fatal("the dead connection answered")
	}
	if err := call(); err != nil {
		t.Fatalf("still on the dead connection: %v", err)
	}
}

func relayUntil(conn net.Conn, target string, born int32, now *atomic.Int32) {
	upstream, err := net.Dial("tcp", target)
	if err != nil {
		conn.Close()
		return
	}
	pipe := func(to, from net.Conn) {
		buffer := make([]byte, 32<<10)
		for {
			n, err := from.Read(buffer)
			if now.Load() != born {
				return
			}
			if err != nil {
				to.Close()
				return
			}
			if _, err := to.Write(buffer[:n]); err != nil {
				return
			}
		}
	}
	go pipe(upstream, conn)
	pipe(conn, upstream)
}
