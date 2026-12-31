package tunnel

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

// BenchmarkTunnel sends as much as it can for eight seconds per line and
// direction. Run it with scripts/bench-tunnel.sh.
func BenchmarkTunnel(b *testing.B) {
	for _, line := range []struct {
		name string
		link link
	}{
		{"direct", link{}},
		{"30ms", link{delay: 15 * time.Millisecond}},
		{"30ms-250Mbit", link{delay: 15 * time.Millisecond, perSecond: 250_000_000 / 8}},
		{"30ms-loss-0.1%", link{delay: 15 * time.Millisecond, loss: 0.001}},
		{"30ms-loss-1%", link{delay: 15 * time.Millisecond, loss: 0.01}},
		{"30ms-outages", link{delay: 15 * time.Millisecond, outage: 100 * time.Millisecond}},
	} {
		for _, direction := range []string{"down", "up"} {
			b.Run(line.name+"/"+direction, func(b *testing.B) {
				receiver, sender := line.link.connect(b)
				if direction == "up" {
					receiver, sender = sender, receiver
				}
				go func() { _, _ = io.Copy(sender, zeros{}) }()
				for b.Loop() {
					speed, pause := receive(b, receiver, 8*time.Second)
					b.ReportMetric(speed*8/1e6, "Mbit/s")
					b.ReportMetric(pause.Seconds()*1000, "ms-longest-pause")
				}
			})
		}
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { return len(p), nil }

func receive(tb testing.TB, conn net.Conn, duration time.Duration) (perSecond float64, longestPause time.Duration) {
	tb.Helper()
	buf := make([]byte, 64<<10)
	start := time.Now()
	total, last := 0, start
	_ = conn.SetReadDeadline(start.Add(duration))
	for {
		n, err := conn.Read(buf)
		now := time.Now()
		longestPause = max(longestPause, now.Sub(last))
		last, total = now, total+n
		if timeout := net.Error(nil); errors.As(err, &timeout) && timeout.Timeout() {
			return float64(total) / now.Sub(start).Seconds(), longestPause
		}
		if err != nil {
			tb.Fatal(err)
		}
	}
}
