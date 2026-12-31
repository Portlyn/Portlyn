package portforward

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/limits"
)

type fakeStore struct {
	mu    sync.Mutex
	items []domain.PortForward
}

func (f *fakeStore) set(items ...domain.PortForward) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.items = items
}

func (f *fakeStore) list(context.Context) ([]domain.PortForward, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.PortForward(nil), f.items...), nil
}

type fakeReputation struct{ healthy, blocked bool }

func (f *fakeReputation) IsBlocked(net.IP) (bool, string) { return f.blocked, "test" }
func (f *fakeReputation) Healthy() bool                   { return f.healthy }
func (f *fakeReputation) Enabled() bool                   { return true }

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

// waitForStatus gives the counters time, they follow the traffic.
func waitForStatus(t *testing.T, m *Manager, reached func(Status) bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !reached(m.Status(1)) {
		if time.Now().After(deadline) {
			t.Fatalf("status %+v", m.Status(1))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func lineEcho(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(conn, conn); _ = conn.Close() }()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

func start(t *testing.T, opts Options, items ...domain.PortForward) (*Manager, *fakeStore) {
	t.Helper()
	source := &fakeStore{items: items}
	opts.List = source.list
	opts.ListenHost = "127.0.0.1"
	if opts.DialLocal == nil {
		opts.DialLocal = LocalDialer(false, nil)
	}
	m := New(opts)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); m.stop() })
	m.Start(ctx)
	return m, source
}

func say(port int, message string) (net.Conn, string, error) {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoa(port)), time.Second)
	if err != nil {
		return nil, "", err
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = conn.Write([]byte(message + "\n"))
	line, err := bufio.NewReader(conn).ReadString('\n')
	return conn, strings.TrimSpace(line), err
}

func forward(port, target int) domain.PortForward {
	return domain.PortForward{ID: 1, Name: "test", Protocol: domain.PortProtocolTCP, ListenPort: port, PortCount: 1, TargetHost: "127.0.0.1", TargetPort: target, Enabled: true}
}

func TestManagerForwardsAndFollowsChanges(t *testing.T) {
	item := forward(freePort(t), lineEcho(t))
	m, source := start(t, Options{}, item)

	conn, got, err := say(item.ListenPort, "hello")
	if err != nil || got != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
	waitForStatus(t, m, func(status Status) bool {
		return status.State == StateListening && status.Active == 1 && status.RxBytes == 6
	})

	item.Name, item.IPAllowlist = "renamed", domain.JSONStringSlice{"127.0.0.0/8"}
	source.set(item)
	_ = m.Sync(context.Background())
	if _, err := conn.Write([]byte("still here\n")); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(conn).ReadString('\n'); err != nil || line != "still here\n" {
		t.Fatalf("connection did not survive a rule change: %q, %v", line, err)
	}

	item.IPBlocklist = domain.JSONStringSlice{"127.0.0.1"}
	source.set(item)
	_ = m.Sync(context.Background())
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("blocked client kept its connection")
	}
	if _, got, err := say(item.ListenPort, "hello"); err == nil {
		t.Fatalf("blocked client got %q", got)
	}
	waitForStatus(t, m, func(status Status) bool {
		return status.Denied == 1 && status.LastDenied != nil && status.LastDenied.IP == "127.0.0.1"
	})

	item.Enabled = false
	source.set(item)
	_ = m.Sync(context.Background())
	if _, _, err := say(item.ListenPort, "hello"); err == nil {
		t.Fatal("disabled forward still accepts connections")
	}
	if status := m.Status(1); status.State != StateDisabled {
		t.Fatalf("status %+v", status)
	}
}

func TestManagerReportsBusyPortAndRecovers(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	item := forward(busy.Addr().(*net.TCPAddr).Port, lineEcho(t))
	m, _ := start(t, Options{}, item)
	if status := m.Status(1); status.State != StateError || !strings.Contains(status.Error, "already in use") {
		t.Fatalf("status %+v", status)
	}
	_ = busy.Close()
	_ = m.Sync(context.Background())
	if _, got, err := say(item.ListenPort, "hello"); err != nil || got != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
	if status := m.Status(1); status.State != StateListening {
		t.Fatalf("status %+v", status)
	}
}

func TestManagerRefusesOwnPorts(t *testing.T) {
	own := lineEcho(t)
	item := forward(freePort(t), own)
	m, _ := start(t, Options{DialLocal: LocalDialer(false, map[int]struct{}{own: {}})}, item)
	if _, got, err := say(item.ListenPort, "hello"); err == nil {
		t.Fatalf("reached an own port, got %q", got)
	}
	if status := m.Status(1); !strings.Contains(status.Error, "own ports") {
		t.Fatalf("status %+v", status)
	}
}

func TestManagerFailsClosed(t *testing.T) {
	echo := lineEcho(t)
	cases := []struct {
		name string
		opts Options
		edit func(*domain.PortForward)
		ok   bool
	}{
		{name: "crowdsec down", opts: Options{Limits: limits.Checker{Reputation: &fakeReputation{}}}},
		{name: "crowdsec down, fail open", opts: Options{Limits: limits.Checker{Reputation: &fakeReputation{}, CrowdSecFailOpen: true}}, ok: true},
		{name: "crowdsec block", opts: Options{Limits: limits.Checker{Reputation: &fakeReputation{healthy: true, blocked: true}}}},
		{name: "not on allowlist", edit: func(f *domain.PortForward) { f.IPAllowlist = domain.JSONStringSlice{"192.0.2.1"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := forward(freePort(t), echo)
			if tc.edit != nil {
				tc.edit(&item)
			}
			start(t, tc.opts, item)
			_, got, err := say(item.ListenPort, "hello")
			if ok := err == nil && got == "hello"; ok != tc.ok {
				t.Fatalf("connected = %v, want %v (%v)", ok, tc.ok, err)
			}
		})
	}
}

type fakePlaces map[string]geoip.Place

func (f fakePlaces) Find(addr netip.Addr) geoip.Place {
	place := f[addr.String()]
	place.HasCountries, place.HasOperators = f != nil, f != nil
	return place
}

func TestRefusalSaysWhichLimitAndWhereFrom(t *testing.T) {
	places := fakePlaces{"203.0.113.5": {Country: "FR", ASN: 64500, Operator: "Example Net"}}
	for name, tc := range map[string]struct {
		places fakePlaces
		edit   func(*domain.PortForward)
		want   Denial
	}{
		"country":     {places, func(f *domain.PortForward) { f.AllowedCountries = domain.JSONStringSlice{"DE"} }, Denial{Reason: "country_not_allowed", Country: "FR", ASN: 64500, Operator: "Example Net"}},
		"operator":    {places, func(f *domain.PortForward) { f.BlockedASNs = domain.JSONUintSlice{64500} }, Denial{Reason: "blocked_operator", Country: "FR", ASN: 64500, Operator: "Example Net"}},
		"no database": {nil, func(f *domain.PortForward) { f.BlockedCountries = domain.JSONStringSlice{"RU"} }, Denial{Reason: "no_country_database"}},
	} {
		item := forward(freePort(t), 1)
		tc.edit(&item)
		m := New(Options{Limits: limits.Checker{Places: tc.places}})
		r := newRunner(m, item)
		if r.allow(netip.MustParseAddr("203.0.113.5")) {
			t.Errorf("%s: was let in", name)
			continue
		}
		got := *r.status().LastDenied
		tc.want.IP, tc.want.At = "203.0.113.5", got.At
		if got != tc.want {
			t.Errorf("%s: got %+v, want %+v", name, got, tc.want)
		}
	}
}

func TestManagerUsesTunnelForNodesAndNeverFallsBack(t *testing.T) {
	echo := lineEcho(t)
	node := uint(7)
	item := forward(freePort(t), echo)
	item.NodeID, item.TunnelPort = &node, 60123
	item.Node = &domain.Node{ID: node, WGTunnelIP: "10.42.0.2"}
	dialed := make(chan string, 1)
	m, source := start(t, Options{
		DialTunnel: func(_ context.Context, network, address string) (net.Conn, error) {
			dialed <- network + " " + address
			return net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(echo)))
		},
	}, item)
	if _, got, err := say(item.ListenPort, "hello"); err != nil || got != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
	if got := <-dialed; got != "tcp 10.42.0.2:60123" {
		t.Fatalf("dialed %q", got)
	}

	item.Node = nil
	source.set(item)
	_ = m.Sync(context.Background())
	if _, got, err := say(item.ListenPort, "hello"); err == nil {
		t.Fatalf("forward of a deleted node reached the local host, got %q", got)
	}
}

func TestManagerSendsProxyHeader(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	received := make(chan []byte, 1)
	go func() {
		conn, err := backend.Accept()
		if err != nil {
			return
		}
		buf := make([]byte, 28)
		_, _ = io.ReadFull(conn, buf)
		received <- buf
		_ = conn.Close()
	}()
	item := forward(freePort(t), backend.Addr().(*net.TCPAddr).Port)
	item.ProxyProtocol = true
	start(t, Options{}, item)
	conn, _, _ := say(item.ListenPort, "hello")
	select {
	case header := <-received:
		if string(header[16:20]) != "\x7f\x00\x00\x01" || int(header[24])<<8|int(header[25]) != conn.LocalAddr().(*net.TCPAddr).Port {
			t.Fatalf("header does not name the client: %x", header)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("backend got no header")
	}
}

func itoa(port int) string { return (&net.TCPAddr{Port: port}).String()[1:] }
