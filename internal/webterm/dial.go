package webterm

import (
	"context"
	"errors"
	"io"
	"net"
	"syscall"

	"portlyn/internal/domain"
)

func (g *Gateway) dial(ctx context.Context, service domain.Service) (net.Conn, error) {
	dialCtx, stop := context.WithTimeout(ctx, dialTimeout)
	defer stop()
	conn, err := g.Dial(dialCtx, service)
	if err == nil {
		return conn, nil
	}
	var reason Reason
	switch {
	case errors.As(err, &reason):
		return nil, reason
	case errors.Is(err, syscall.ECONNREFUSED):
		return nil, Refused
	}
	return nil, Unreachable
}

// Probe reports whether an SSH server answers. Behind a node only its greeting
// tells, the node accepts every connection first.
func (g *Gateway) Probe(ctx context.Context, service domain.Service) error {
	conn, err := g.dial(ctx, service)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetReadDeadline(deadline)
	}
	greeting := make([]byte, 4)
	if _, err := io.ReadFull(conn, greeting); err != nil || string(greeting) != "SSH-" {
		return WrongProtocol
	}
	return nil
}
