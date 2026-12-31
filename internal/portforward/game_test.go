package portforward

import (
	"context"
	"io"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/games/gamestest"
)

func gameStatus(m *Manager) *GameStatus {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return m.Games(ctx, []uint{1})[1]
}

func TestGamesAreAskedThroughThePort(t *testing.T) {
	for _, tc := range []struct {
		name, game, protocol string
		target               int
		online               bool
		players              int
	}{
		{"minecraft", "minecraft-java", "tcp", gamestest.Minecraft(t, "a", 3), true, 3},
		{"bedrock", "minecraft-bedrock", "udp", gamestest.Bedrock(t, 2), true, 2},
		{"source", "counter-strike-2", "udp", gamestest.Source(t, 5), true, 5},
		{"stopped", "minecraft-java", "tcp", freePort(t), false, 0},
		{"no protocol", "terraria", "tcp", lineEcho(t), true, 0},
	} {
		item := forward(freePort(t), tc.target)
		item.Game, item.Protocol = tc.game, tc.protocol
		m, _ := start(t, Options{}, item)
		got := gameStatus(m)
		if got == nil || got.Online != tc.online || got.Players != tc.players {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
	item := forward(freePort(t), lineEcho(t))
	if m, _ := start(t, Options{}, item); gameStatus(m) != nil {
		t.Error("a port without a game has a status")
	}
}

func TestGameAnswersAreKept(t *testing.T) {
	asked := make(chan struct{}, 10)
	port := gamestest.UDP(t, func([]byte) []byte { asked <- struct{}{}; return nil })
	item := forward(freePort(t), port)
	item.Game, item.Protocol = "minecraft-bedrock", "udp"
	m, source := start(t, Options{}, item)
	for range 3 {
		if got := gameStatus(m); got == nil || got.Online {
			t.Fatalf("got %+v", got)
		}
	}
	if len(asked) != 3 {
		t.Fatalf("%d packets for one question", len(asked))
	}
	item.Game = "factorio"
	source.set(item)
	_ = m.Sync(context.Background())
	if got := gameStatus(m); got != nil {
		t.Fatalf("another game has the old status %+v", got)
	}
}

func dockerHub(t *testing.T, items ...domain.PortForward) *Manager {
	source := &fakeStore{items: items}
	m := New(Options{
		List:       source.list,
		ListenHost: "127.0.0.2",
		DialLocal:  LocalDialer(false, nil),
		Gateway:    netip.MustParseAddr("127.0.0.1"),
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); m.stop() })
	m.Start(ctx)
	return m
}

func TestUnpublishedPortsAreNamed(t *testing.T) {
	item := forward(freePort(t), 1)
	item.Protocol, item.PortCount = domain.PortProtocolTCPUDP, 2
	ports := itoa(item.ListenPort) + "-" + itoa(item.ListenPort+1)
	m := dockerHub(t, item)
	want := []string{ports + ":" + ports, ports + ":" + ports + "/udp"}
	waitForStatus(t, m, func(status Status) bool { return slices.Equal(status.Unpublished, want) })
	if status := m.Status(1); status.State != StateListening {
		t.Fatalf("status %+v", status)
	}
}

func TestPublishedPortsAreFine(t *testing.T) {
	host, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	item := forward(host.Addr().(*net.TCPAddr).Port, 1)
	arrived := make(chan struct{}, 1)
	go func() {
		if conn, err := host.Accept(); err == nil {
			_, _ = io.Copy(io.Discard, conn)
			arrived <- struct{}{}
		}
	}()
	m := dockerHub(t, item)
	<-arrived
	waitForStatus(t, m, func(status Status) bool {
		m.mu.RLock()
		defer m.mu.RUnlock()
		return len(m.runners[1].unsettled()) == 0
	})
	if status := m.Status(1); len(status.Unpublished) != 0 {
		t.Fatalf("status %+v", status)
	}
}
