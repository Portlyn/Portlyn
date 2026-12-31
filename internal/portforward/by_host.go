package portforward

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/games"
)

const (
	handshakeTimeout = 5 * time.Second
	farewellTimeout  = time.Second
)

// The first text covers both cases on purpose, it must not tell which names
// exist.
const (
	textNoServer = "There is no server under this name, or your address is not allowed. Open your join link again."
	textStopped  = "This server is not running right now."
)

// hostListener shares one port between Minecraft servers by the name in the
// handshake.
type hostListener struct {
	manager  *Manager
	listener net.Listener
	waiting  budget
	hosts    atomic.Pointer[map[string]*runner]
}

func (m *Manager) closeShared(wanted map[uint]domain.PortForward) {
	for port, item := range m.shared {
		used := false
		for _, forward := range wanted {
			used = used || (forward.Hostname != "" && forward.ListenPort == port)
		}
		if !used {
			_ = item.listener.Close()
			delete(m.shared, port)
		}
	}
}

func (m *Manager) openShared(wanted map[uint]domain.PortForward) {
	byPort := make(map[int]map[string]*runner)
	for id, item := range wanted {
		if item.Hostname == "" {
			continue
		}
		if byPort[item.ListenPort] == nil {
			byPort[item.ListenPort] = make(map[string]*runner)
		}
		byPort[item.ListenPort][item.Hostname] = m.runners[id]
	}
	for port, hosts := range byPort {
		current := m.shared[port]
		var failed error
		if current == nil {
			if current, failed = m.listenByHost(port); failed == nil {
				m.shared[port] = current
			}
		}
		for _, target := range hosts {
			target.mu.Lock()
			target.listened(domain.PortProtocolTCP, 0, failed)
			target.mu.Unlock()
		}
		if failed == nil {
			current.hosts.Store(&hosts)
		}
	}
}

func (m *Manager) listenByHost(port int) (*hostListener, error) {
	listener, err := net.Listen("tcp", net.JoinHostPort(m.opts.ListenHost, strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	item := &hostListener{manager: m, listener: listener, waiting: budget{total: 512, perSource: 16}}
	item.hosts.Store(&map[string]*runner{})
	go item.accept()
	return item, nil
}

func (l *hostListener) accept() {
	for {
		conn, err := l.listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		remote := addrPortOf(conn.RemoteAddr())
		if l.manager.isOwnConnection(remote.Addr()) || !l.waiting.take(remote.Addr()) {
			_ = conn.Close()
			continue
		}
		go l.serve(conn, remote)
	}
}

func (l *hostListener) serve(conn net.Conn, remote netip.AddrPort) {
	defer conn.Close()
	target, hello, source := l.greet(conn, remote)
	l.waiting.give(remote.Addr())
	if target == nil {
		return
	}
	buffered, _ := source.Peek(source.Buffered())
	first := append(hello.Raw, buffered...)
	_ = conn.SetDeadline(time.Time{})
	if !target.handleTCP(conn, remote, 0, first) {
		_ = conn.SetDeadline(time.Now().Add(farewellTimeout))
		refuse(conn, source, hello, textStopped)
	}
}

// greet returns the target when the visitor may use it. Everybody else has got
// an answer already.
func (l *hostListener) greet(conn net.Conn, remote netip.AddrPort) (*runner, games.Handshake, *bufio.Reader) {
	_ = conn.SetDeadline(time.Now().Add(handshakeTimeout))
	source := bufio.NewReader(conn)
	if first, err := source.Peek(1); err != nil {
		return nil, games.Handshake{}, nil
	} else if first[0] == 0 {
		l.manager.tickets.serve(source, conn, remote.Addr())
		return nil, games.Handshake{}, nil
	}
	hello, err := games.ReadHandshake(source)
	if err != nil {
		return nil, hello, nil
	}
	target := (*l.hosts.Load())[hello.Host]
	if target != nil {
		if reason := target.check(remote.Addr()); reason != "" {
			target.refused(reason, remote.Addr())
		} else if target.track(conn, remote.Addr()) {
			return target, hello, source
		}
	}
	refuse(conn, source, hello, textNoServer)
	return nil, hello, nil
}

// refuse waits for the client to hang up. Closing with unread data would
// throw the message away.
func refuse(conn net.Conn, source *bufio.Reader, hello games.Handshake, message string) {
	if games.Refuse(conn, source, hello, message) != nil {
		return
	}
	if half, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = half.CloseWrite()
	}
	_ = conn.SetReadDeadline(time.Now().Add(farewellTimeout))
	_, _ = io.CopyN(io.Discard, source, 4096)
}
