package proxy

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

func TestTheRequestLogKnowsBothDirections(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "" {
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(w, "thanks")
			return
		}
		conn, buffered, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		line, _ := buffered.ReadString('\n')
		_, _ = io.WriteString(conn, strings.Repeat(line, 3))
	}))
	defer upstream.Close()
	recorder, err := accesslog.New(accesslog.Options{Capacity: 10})
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(newFakeRoutingStore(routing.RouteConfig{
		ID: "1", ServiceID: 1, ServiceName: "svc", Host: "app.example.com", Path: "/", TargetURL: upstream.URL,
		Service:         domain.Service{ID: 1, Name: "svc", Domain: domain.Domain{Name: "app.example.com"}},
		EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic},
	}), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{LocalCacheTTL: time.Hour, LocalCacheCapacity: 16, AccessLog: recorder})
	hub := httptest.NewServer(manager.Handler())
	defer hub.Close()

	latest := func(path string) accesslog.Entry {
		t.Helper()
		for range 200 {
			if items := recorder.List(accesslog.Filter{Query: path}, 1); len(items) == 1 {
				return items[0]
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("%s is not in the log", path)
		return accesslog.Entry{}
	}

	upload, _ := http.NewRequest(http.MethodPost, hub.URL+"/upload", strings.NewReader(strings.Repeat("x", 5000)))
	upload.Host = "app.example.com"
	response, err := http.DefaultClient.Do(upload)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if got := latest("/upload"); got.BytesIn != 5000 || got.Bytes != len("thanks") {
		t.Fatalf("%d in, %d out", got.BytesIn, got.Bytes)
	}

	address, _ := url.Parse(hub.URL)
	conn, err := net.Dial("tcp", address.Host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "GET /socket HTTP/1.1\r\nHost: app.example.com\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	reader := bufio.NewReader(conn)
	switched, err := http.ReadResponse(reader, nil)
	if err != nil || switched.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("%+v %v", switched, err)
	}
	_, _ = io.WriteString(conn, "hello\n")
	if answer, _ := io.ReadAll(reader); string(answer) != "hello\nhello\nhello\n" {
		t.Fatalf("%q", answer)
	}
	_ = conn.Close()
	if got := latest("/socket"); got.BytesIn != 6 || got.Bytes != 18 {
		t.Fatalf("%d in, %d out", got.BytesIn, got.Bytes)
	}
}
