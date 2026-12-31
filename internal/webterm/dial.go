package webterm

import (
	"context"
	"errors"
	"io"
	"net"
	"syscall"

	"portlyn/internal/domain"
)

func (g *Gateway) dial(ctx context.Context, service domain.Service) (net.Conn, domain.Service, error) {
	dialCtx, stop := context.WithTimeout(ctx, dialTimeout)
	defer stop()
	conn, machine, err := g.Dial(dialCtx, service)
	if err == nil {
		return conn, machine, nil
	}
	var reason Reason
	switch {
	case errors.As(err, &reason):
		return nil, service, reason
	case errors.Is(err, syscall.ECONNREFUSED):
		return nil, service, Refused
	}
	return nil, service, Unreachable
}

// Probe reports whether an SSH server answers. Behind a node only its greeting
// tells, the node accepts every connection first.
func (g *Gateway) Probe(ctx context.Context, service domain.Service) error {
	conn, _, err := g.dial(ctx, service)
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
