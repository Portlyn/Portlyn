package webterm

import (
	"context"
	"io"
	"net"
)

// runVNC only carries bytes. The page speaks the protocol and signs in, the
// password never reaches the hub.
func (s *session) runVNC(ctx context.Context) error {
	conn, err := s.gateway.dial(ctx, s.visit.Service)
	if err != nil {
		return err
	}
	defer closeWith(ctx, conn)()
	s.begin(ctx, "")

	go func() {
		for {
			msg, err := s.next(ctx)
			if err != nil {
				return
			}
			if vncInput(msg.data) {
				s.active()
			}
			if _, err := conn.Write(msg.data); err != nil {
				s.cancel(ConnectionLost)
				return
			}
		}
	}()

	buffer := make([]byte, 32<<10)
	for {
		n, err := conn.Read(buffer)
		if n > 0 {
			if err := s.send(ctx, buffer[:n]); err != nil {
				return ClosedByUser
			}
		}
		if err == io.EOF {
			return Exited
		}
		if err != nil {
			return ConnectionLost
		}
	}
}

// vncInput recognizes keys, pointer and clipboard. The page also asks for new
// pictures all the time, which does not mean that anybody is there.
func vncInput(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	switch data[0] {
	case 4, 5, 6, 255:
		return true
	}
	return false
}

// closeWith closes the connection as soon as the session has to end.
func closeWith(ctx context.Context, conn net.Conn) func() {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	return func() {
		stop()
		_ = conn.Close()
	}
}
