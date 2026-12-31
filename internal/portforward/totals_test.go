package portforward

import (
	"context"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestTotalsGoOnWhenAPortChanges(t *testing.T) {
	target, port := lineEcho(t), freePort(t)
	item := forward(port, target)
	item.ID = 1
	m, store := start(t, Options{}, item)
	talk := func(port int) {
		conn, _, err := say(port, "hello")
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.Close()
	}
	talk(port)
	waitForStatus(t, m, func(status Status) bool { return status.TxBytes > 0 && status.Active == 0 })
	before := m.Totals()[1]
	if before.Connections != 1 || before.BytesIn == 0 || before.BytesOut == 0 {
		t.Fatalf("%+v", before)
	}

	moved := freePort(t)
	item.ListenPort = moved
	store.set(item)
	if err := m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	talk(moved)
	deadline := time.Now().Add(5 * time.Second)
	for m.Totals()[1].BytesOut < 2*before.BytesOut && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if after := m.Totals()[1]; after.Connections != 2 || after.BytesOut != 2*before.BytesOut {
		t.Fatalf("%+v after %+v", after, before)
	}
	store.set([]domain.PortForward{}...)
	if err := m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if gone := m.Totals()[1]; gone.Connections != 2 {
		t.Fatalf("%+v", gone)
	}
}
