package proxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// silentConn swallows everything once it is cut, like a machine without power.
type silentConn struct {
	net.Conn
	cut <-chan struct{}
}

func (c silentConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	select {
	case <-c.cut:
		select {}
	default:
		return n, err
	}
}

func TestSilentHTTP2TargetIsDialedAgain(t *testing.T) {
	target := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Proto)
	}))
	target.EnableHTTP2 = true
	target.StartTLS()
	defer target.Close()

	cut := make(chan struct{})
	var once sync.Once
	transport := target.Client().Transport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := new(net.Dialer).DialContext(ctx, network, address)
		once.Do(func() { conn = silentConn{conn, cut} })
		return conn, err
	}
	noticeSilence(transport, 50*time.Millisecond)

	get := func() (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
		resp, err := transport.RoundTrip(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		raw, err := io.ReadAll(resp.Body)
		return string(raw), err
	}
	if got, err := get(); err != nil || got != "HTTP/2.0" {
		t.Fatalf("%q %v", got, err)
	}
	close(cut)
	started := time.Now()
	_, _ = get()
	if got, err := get(); err != nil || time.Since(started) > 3*time.Second {
		t.Fatalf("%q %v after %s", got, err, time.Since(started))
	}
}
