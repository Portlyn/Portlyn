package proxy

import (
	"context"
	"net"
	"net/url"
	"slices"
	"strings"
	"syscall"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/webterm"
)

const terminalDialTimeout = 10 * time.Second

func leadsTo(service, machine domain.Service) bool {
	return slices.ContainsFunc(service.AllTargets(), func(target domain.ServiceTarget) bool {
		return target.URL == machine.TargetURL && target.SameNode(machine.NodeID)
	})
}

// TerminalDialer connects to the first SSH or VNC target that answers. It wakes
// a machine when none does.
func (m *Manager) TerminalDialer(blockPrivate bool) func(context.Context, domain.Service) (net.Conn, domain.Service, error) {
	dial := m.terminalDial(blockPrivate)
	return func(ctx context.Context, service domain.Service) (net.Conn, domain.Service, error) {
		if len(service.Targets) == 0 {
			ctx, cancel := context.WithTimeout(ctx, terminalDialTimeout)
			defer cancel()
			conn, err := dial(ctx, service)
			return conn, service, err
		}
		targets := service.AllTargets()
		rank := func(target domain.ServiceTarget) int {
			return m.targets.rank(target.ID, service.LastDeployedAt, time.Now())
		}
		slices.SortStableFunc(targets, func(a, b domain.ServiceTarget) int { return rank(a) - rank(b) })
		var last error
		for i, target := range targets {
			limit := quickDialTimeout
			if i == len(targets)-1 {
				limit = terminalDialTimeout
			}
			machine := service.At(target)
			conn, err := greeted(ctx, limit, func(ctx context.Context) (net.Conn, error) { return dial(ctx, machine) })
			if err == nil {
				m.targets.answered(target.ID)
				return conn, machine, nil
			}
			if last = err; ctx.Err() != nil {
				return nil, service, last
			}
			m.targets.failed(target.ID, time.Now())
		}
		if _, waiting := m.wakeSleeper(ctx, service, targets); waiting {
			return nil, service, webterm.Waking
		}
		return nil, service, last
	}
}

// terminalDial reaches a service on a node only through that node, never from
// the hub's own network.
func (m *Manager) terminalDial(blockPrivate bool) func(context.Context, domain.Service) (net.Conn, error) {
	control := makeDialControl(blockPrivate)
	local := &net.Dialer{Control: func(network, address string, conn syscall.RawConn) error {
		if control(network, address, conn) != nil {
			return webterm.Blocked
		}
		return nil
	}}
	return func(ctx context.Context, service domain.Service) (net.Conn, error) {
		target, err := url.Parse(strings.TrimSpace(service.TargetURL))
		if err != nil {
			return nil, err
		}
		if service.NodeID == nil {
			return local.DialContext(ctx, "tcp", net.JoinHostPort(target.Hostname(), domain.TargetPort(target)))
		}
		nodeTarget, ok := domain.ResolveNodeTarget(service, service.TargetURL)
		if !ok || m.tunnelDialer == nil || !m.tunnelDialer.Started() {
			return nil, webterm.NodeOffline
		}
		if target, err = url.Parse(nodeTarget.URL); err != nil {
			return nil, err
		}
		return m.tunnelDialer.DialContext(ctx, "tcp", target.Host)
	}
}

// greetedConn gives back the first byte that was read to see whether anybody is
// there.
type greetedConn struct {
	net.Conn
	first []byte
}

func (c *greetedConn) Read(p []byte) (int, error) {
	if len(c.first) > 0 && len(p) > 0 {
		n := copy(p, c.first)
		c.first = c.first[n:]
		return n, nil
	}
	return c.Conn.Read(p)
}

// greeted waits for the first byte. SSH and VNC servers speak first, and a node
// takes every connection before it knows whether the target does.
func greeted(ctx context.Context, limit time.Duration, dial func(context.Context) (net.Conn, error)) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	conn, err := dial(ctx)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	first := make([]byte, 1)
	if _, err := conn.Read(first); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &greetedConn{conn, first}, conn.SetReadDeadline(time.Time{})
}
