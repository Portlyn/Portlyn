package games_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/games"
	"portlyn/internal/games/gamestest"
)

func TestListIsSane(t *testing.T) {
	seen := map[string]bool{}
	if len(games.All()) < 25 {
		t.Fatalf("only %d games", len(games.All()))
	}
	for _, game := range games.All() {
		if game.ID == "" || seen[game.ID] || strings.Trim(game.ID, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" || len(game.ID) > 64 {
			t.Errorf("bad or repeated id %q", game.ID)
		}
		seen[game.ID] = true
		if source, err := url.Parse(game.Source); err != nil || source.Scheme != "https" || source.Host == "" {
			t.Errorf("%s: no source", game.ID)
		}
		if game.Name == "" || len(game.Ports) == 0 {
			t.Errorf("%s: incomplete", game.ID)
			continue
		}
		used := map[string]bool{}
		for _, ports := range game.Ports {
			if !slices.Contains([]string{"tcp", "udp", "tcp+udp"}, ports.Protocol) || ports.Count < 1 || ports.Count > 100 {
				t.Errorf("%s: bad ports %+v", game.ID, ports)
			}
			for port := ports.First; port < ports.First+ports.Count; port++ {
				if port < 1024 || port > 65535 {
					t.Errorf("%s: port %d", game.ID, port)
				}
				for _, protocol := range strings.Split(ports.Protocol, "+") {
					key := fmt.Sprint(protocol, port)
					if used[key] {
						t.Errorf("%s: %s twice", game.ID, key)
					}
					used[key] = true
				}
			}
		}
		if game.Query == "" {
			continue
		}
		answered := 0
		for _, ports := range game.Ports {
			answered += len(game.QueryOffsets(ports.Protocol, ports.First, ports.Count))
		}
		if answered != max(len(game.QueryPorts), 1) {
			t.Errorf("%s: the query port is not among its ports", game.ID)
		}
	}
}

func TestQueryOffsetsFollowMovedPorts(t *testing.T) {
	for _, tc := range []struct {
		game, protocol string
		first, count   int
		want           []int
	}{
		{"valheim", "udp", 2456, 2, []int{1}},
		{"valheim", "udp", 3000, 2, []int{1}},
		{"valheim", "udp", 3000, 1, nil},
		{"valheim", "tcp", 2456, 2, nil},
		{"minecraft-java", "tcp", 4000, 1, []int{0}},
		{"ark-evolved", "udp", 7777, 2, nil},
		{"ark-evolved", "udp", 27020, 1, []int{0}},
		{"sons-of-the-forest", "udp", 27016, 1, []int{0}},
		{"sons-of-the-forest", "udp", 8766, 1, nil},
		{"factorio", "udp", 34197, 1, nil},
	} {
		game, _ := games.Find(tc.game)
		if got := game.QueryOffsets(tc.protocol, tc.first, tc.count); !slices.Equal(got, tc.want) {
			t.Errorf("%s %s %d+%d: got %v, want %v", tc.game, tc.protocol, tc.first, tc.count, got, tc.want)
		}
	}
}

func TestBeside(t *testing.T) {
	for _, tc := range []struct {
		game, protocol string
		first, count   int
		want           bool
	}{
		{"valheim", "udp", 3000, 2, false},
		{"teamspeak", "udp", 9988, 1, false},
		{"teamspeak", "tcp", 30034, 1, true},
		{"ark-evolved", "udp", 27015, 1, true},
		{"dont-starve-together", "udp", 10998, 1, true},
		{"dont-starve-together", "udp", 11000, 1, false},
	} {
		game, _ := games.Find(tc.game)
		if got := game.Beside(tc.protocol, tc.first, tc.count); got != tc.want {
			t.Errorf("%s %s %d+%d: got %v", tc.game, tc.protocol, tc.first, tc.count, got)
		}
	}
}

func ask(t *testing.T, id string, port int) (games.Info, error) {
	t.Helper()
	game, _ := games.Find(id)
	conn, err := net.Dial(game.QueryNetwork(), fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return game.Ask(ctx, conn)
}

func TestAsk(t *testing.T) {
	for _, tc := range []struct {
		game string
		port int
		want games.Info
	}{
		{"minecraft-java", gamestest.Minecraft(t, "home", 3), games.Info{Players: 3, MaxPlayers: 20, Version: "1.21.4"}},
		{"minecraft-bedrock", gamestest.Bedrock(t, 2), games.Info{Players: 2, MaxPlayers: 10, Version: "1.21.60"}},
		{"valheim", gamestest.Source(t, 4), games.Info{Players: 4, MaxPlayers: 10, Version: "0.220.5"}},
	} {
		if got, err := ask(t, tc.game, tc.port); err != nil || got != tc.want {
			t.Errorf("%s: got %+v, %v", tc.game, got, err)
		}
	}
}

func TestAskSurvivesNonsense(t *testing.T) {
	answers := []string{"", "x", "\xff\xff\xff\xffI", "\xff\xff\xff\xffI\x11a\x00b\x00c\x00d\x00", "\xff\xff\xff\xffA\x01\x02\x03\x04", "\x1c" + strings.Repeat("\x00", 40)}
	for _, answer := range answers {
		port := gamestest.UDP(t, func([]byte) []byte { return []byte(answer) })
		for _, id := range []string{"minecraft-bedrock", "valheim"} {
			if got, err := ask(t, id, port); err == nil {
				t.Errorf("%s made %+v of %q", id, got, answer)
			}
		}
	}
}

func handshake(raw []byte) (games.Handshake, error) {
	return games.ReadHandshake(bufio.NewReader(bytes.NewReader(raw)))
}

func TestReadHandshake(t *testing.T) {
	for host, want := range map[string]string{
		"mc.example.com":              "mc.example.com",
		"MC.Example.com.":             "mc.example.com",
		"mc.example.com\x00FML3\x00":  "mc.example.com",
		"mc.example.com.\x00FML2\x00": "mc.example.com",
	} {
		raw := gamestest.Hello(host, false)
		got, err := handshake(append(raw, "login"...))
		if err != nil || got.Host != want || got.Status || got.Protocol != 769 || !bytes.Equal(got.Raw, raw) {
			t.Errorf("%q: %+v, %v", host, got, err)
		}
	}
	if got, err := handshake(gamestest.Hello("a.example", true)); err != nil || !got.Status {
		t.Errorf("status: %+v, %v", got, err)
	}
	if got, err := handshake([]byte{0xFE, 0x01}); err != nil || !got.Legacy || !got.Status {
		t.Errorf("legacy: %+v, %v", got, err)
	}
	for _, raw := range []string{
		"GET / HTTP/1.1\r\n\r\n",
		"\xff\xff\xff\xff\xff\xff",
		"\x81\x10" + strings.Repeat("a", 2049),
		"\x05\x01\x2f\x00\x00\x00",
		"\x07\x00\x2f\xff\x01a\x00\x01",
	} {
		if got, err := handshake([]byte(raw)); err == nil {
			t.Errorf("%q was read as %+v", raw, got)
		}
	}
}

func FuzzReadHandshake(f *testing.F) {
	f.Add(gamestest.Hello("mc.example.com", true))
	f.Add([]byte{0xFE, 0x01})
	f.Fuzz(func(t *testing.T, raw []byte) {
		if got, err := handshake(raw); err == nil && !got.Legacy && !bytes.HasPrefix(raw, got.Raw) {
			t.Fatalf("%x is not the start of %x", got.Raw, raw)
		}
	})
}

func refuse(t *testing.T, sent []byte) []byte {
	t.Helper()
	server, client := net.Pipe()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(2 * time.Second))
	go func() {
		defer server.Close()
		source := bufio.NewReader(server)
		hello, err := games.ReadHandshake(source)
		if err != nil {
			return
		}
		_ = games.Refuse(server, source, hello, "No server here")
	}()
	go func() { _, _ = client.Write(sent) }()
	got, _ := io.ReadAll(client)
	return got
}

func TestRefuse(t *testing.T) {
	if got := refuse(t, gamestest.Hello("x.example", false)); string(got) != "\x1b\x00\x19"+`{"text":"No server here"}` {
		t.Errorf("join: %q", got)
	}
	ping := "\x09\x01\x00\x00\x00\x00\x00\x00\x00\x07"
	got := refuse(t, append(gamestest.Hello("x.example", true), ping...))
	if !bytes.Contains(got, []byte(`"description":{"text":"No server here"}`)) || !bytes.Contains(got, []byte(`"protocol":769`)) || !bytes.HasSuffix(got, []byte(ping)) {
		t.Errorf("status: %q", got)
	}
	want, _ := hex.DecodeString("ff000e" + "004e006f002000730065007200760065007200200068006500720065")
	if got := refuse(t, []byte{0x02}); !bytes.Equal(got, want) {
		t.Errorf("old client joining: %x", got)
	}
	if got := refuse(t, []byte{0xFE, 0x01}); !bytes.HasPrefix(got, []byte{0xff, 0, 0x21, 0, 0xa7, 0, '1', 0, 0}) {
		t.Errorf("old client asking: %x", got)
	}
}
