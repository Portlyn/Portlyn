package relay

import (
	"errors"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const TCPIdleTimeout = 2 * time.Hour

// Counter adds up traffic from the client (Rx) and to the client (Tx).
type Counter struct {
	Rx atomic.Int64
	Tx atomic.Int64
}

type closeWriter interface {
	CloseWrite() error
}

// TCP copies both directions until each side is done. A direction that ends
// only half-closes its peer, so a client may stop sending and still read.
func TCP(client, upstream net.Conn, idle time.Duration, counter *Counter) {
	relay(client, upstream, idle, 32*1024, counter)
}

// Datagrams copies between two connected UDP sockets until both are idle.
func Datagrams(client, upstream net.Conn, idle time.Duration, counter *Counter) {
	relay(client, upstream, idle, maxDatagram, counter)
}

func relay(client, upstream net.Conn, idle time.Duration, bufferSize int, counter *Counter) {
	if counter == nil {
		counter = &Counter{}
	}
	var lastActivity atomic.Int64
	lastActivity.Store(time.Now().UnixNano())

	pipe := func(dst, src net.Conn, total *atomic.Int64) {
		buf := make([]byte, bufferSize)
		for {
			_ = src.SetReadDeadline(time.Now().Add(idle))
			n, readErr := src.Read(buf)
			if n > 0 {
				lastActivity.Store(time.Now().UnixNano())
				written, writeErr := dst.Write(buf[:n])
				total.Add(int64(written))
				if writeErr != nil {
					_ = src.Close()
					_ = dst.Close()
					return
				}
			}
			if readErr == nil {
				continue
			}
			if isTimeout(readErr) && time.Since(time.Unix(0, lastActivity.Load())) < idle {
				continue
			}
			if half, ok := dst.(closeWriter); ok && errors.Is(readErr, io.EOF) {
				_ = half.CloseWrite()
				return
			}
			_ = src.Close()
			_ = dst.Close()
			return
		}
	}

	var wg sync.WaitGroup
	wg.Go(func() { pipe(upstream, client, &counter.Rx) })
	wg.Go(func() { pipe(client, upstream, &counter.Tx) })
	wg.Wait()
	_ = client.Close()
	_ = upstream.Close()
}

// isTimeout also knows the timeouts of connections through the tunnel, which
// are not os.ErrDeadlineExceeded.
func isTimeout(err error) bool {
	netErr, ok := errors.AsType[net.Error](err)
	return ok && netErr.Timeout()
}
