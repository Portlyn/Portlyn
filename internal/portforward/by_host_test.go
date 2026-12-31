package portforward

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/games/gamestest"
)

func minecraftForward(id uint, port, target int, host string) domain.PortForward {
	item := forward(port, target)
	item.ID, item.Game, item.Hostname = id, "minecraft-java", host
	return item
}

func knock(t *testing.T, port int, sent []byte) string {
	t.Helper()
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, _ = conn.Write(sent)
	got, _ := io.ReadAll(conn)
	return string(got)
}

func TestMinecraftByHostName(t *testing.T) {
	port := freePort(t)
	survival := minecraftForward(1, port, gamestest.Minecraft(t, "survival", 1), "survival.example.com")
	creative := minecraftForward(2, port, gamestest.Minecraft(t, "creative", 2), "creative.example.com")
	stopped := minecraftForward(3, port, freePort(t), "stopped.example.com")
	closed := minecraftForward(4, port, gamestest.Minecraft(t, "closed", 0), "closed.example.com")
	closed.JoinRequired = true
	m, source := start(t, Options{}, survival, creative, stopped, closed)

	for host, want := range map[string]string{
		"survival.example.com":              "survival says hello to survival.example.com",
		"CREATIVE.example.com.\x00FML3\x00": "creative says hello to creative.example.com",
		"stopped.example.com":               textStopped,
		"closed.example.com":                textNoServer,
		"unknown.example.com":               textNoServer,
		"":                                  textNoServer,
	} {
		if got := knock(t, port, append(gamestest.Hello(host, false), "login start"...)); !strings.Contains(got, want) {
			t.Errorf("%q joins: got %q", host, got)
		}
	}
	if got := knock(t, port, gamestest.Hello("creative.example.com", true)); !strings.Contains(got, `"online":2`) {
		t.Errorf("server list: %q", got)
	}
	if got := knock(t, port, []byte{0xFE, 0x01}); !strings.HasPrefix(got, "\xff") {
		t.Errorf("old client: %q", got)
	}
	if status := m.Status(4); status.Denied != 1 || status.State != StateListening {
		t.Errorf("closed port: %+v", status)
	}

	survival.Hostname = "world.example.com"
	source.set(survival)
	_ = m.Sync(context.Background())
	if got := knock(t, port, gamestest.Hello("world.example.com", false)); !strings.Contains(got, "survival says hello") {
		t.Errorf("renamed: %q", got)
	}
	if got := knock(t, port, gamestest.Hello("creative.example.com", false)); !strings.Contains(got, textNoServer) {
		t.Errorf("deleted: %q", got)
	}

	survival.Hostname = ""
	source.set(survival)
	_ = m.Sync(context.Background())
	if got := knock(t, port, gamestest.Hello("any.example.com", false)); !strings.Contains(got, "survival says hello to any.example.com") {
		t.Errorf("without a host name: %q", got)
	}
}

func TestMinecraftListenerDropsNonsenseAndSilence(t *testing.T) {
	port := freePort(t)
	start(t, Options{}, minecraftForward(1, port, gamestest.Minecraft(t, "a", 0), "a.example.com"))
	for _, raw := range []string{"GET / HTTP/1.1\r\n\r\n", "\xff\xff\xff\xff\xff"} {
		if got := knock(t, port, []byte(raw)); got != "" {
			t.Errorf("%q got an answer: %q", raw, got)
		}
	}
	var silent []net.Conn
	for range 17 {
		conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		silent = append(silent, conn)
	}
	last := silent[16]
	_ = last.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := last.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("one address holds more than 16 connections: %v", err)
	}
	_ = silent[0].SetReadDeadline(time.Now().Add(handshakeTimeout + 2*time.Second))
	if _, err := silent[0].Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("a silent connection stays open: %v", err)
	}
}

func TestMinecraftGuestShowsATicketOnTheSharedPort(t *testing.T) {
	port := freePort(t)
	m, _ := start(t, Options{}, minecraftForward(1, port, 1, "a.example.com"))
	if got := showTicket(t, m, "tcp", port); got.ticket != "ticket-7" {
		t.Fatalf("got %+v", got)
	}
}

func TestProxyHeaderComesBeforeTheHandshake(t *testing.T) {
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	received := make(chan string, 1)
	go func() {
		conn, err := backend.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		source := bufio.NewReader(conn)
		line, _ := source.ReadString('\n')
		hello := gamestest.Hello("a.example.com", false)
		rest := make([]byte, len(hello))
		_, _ = io.ReadFull(source, rest)
		if bytes.Equal(rest, hello) {
			received <- line
		}
	}()
	item := minecraftForward(1, freePort(t), backend.Addr().(*net.TCPAddr).Port, "a.example.com")
	item.ProxyProtocol, item.ProxyProtocolVersion = true, 1
	start(t, Options{}, item)
	go knock(t, item.ListenPort, gamestest.Hello("a.example.com", false))
	select {
	case line := <-received:
		if !strings.HasPrefix(line, "PROXY TCP4 127.0.0.1 127.0.0.1 ") || !strings.HasSuffix(line, " "+itoa(item.ListenPort)+"\r\n") {
			t.Fatalf("got %q", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no header")
	}
}
