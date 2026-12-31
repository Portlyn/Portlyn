package tunnel

import (
	"context"
	"net/netip"
	"testing"
	"time"
)

func TestNodeTakesCommandsOnlyFromTheHub(t *testing.T) {
	hub, node := link{}.start(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hub.Tell(ctx, "10.42.0.2", CommandRefresh); err == nil {
		t.Fatal("a node without a listener took a command")
	}

	listener, err := node.ListenTCP(ControlPort)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	hubIP := netip.MustParseAddr("10.42.0.1")
	commands := make(chan string, 1)
	go ServeControl(listener, func(addr netip.Addr) bool { return addr == hubIP }, func(command string) { commands <- command })
	start := time.Now()
	if err := hub.Tell(ctx, "10.42.0.2", CommandRefresh); err != nil {
		t.Fatal(err)
	}
	if got := <-commands; got != CommandRefresh || time.Since(start) > time.Second {
		t.Fatalf("got %q after %s", got, time.Since(start))
	}

	hubIP = netip.MustParseAddr("10.42.0.9")
	if err := hub.Tell(ctx, "10.42.0.2", CommandRemoved); err == nil {
		t.Fatal("a stranger could tell the node what to do")
	}
	if len(commands) > 0 {
		t.Fatalf("the node followed %q of a stranger", <-commands)
	}
}
