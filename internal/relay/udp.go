package relay

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	maxDatagram      = 65535
	sessionQueue     = 128
	udpIdleTimeout   = 2 * time.Minute
	udpUnrepliedTime = 15 * time.Second
	UDPMaxSessions   = 4096
	udpMaxPerSource  = 64
)

// Packet names the sender and the local address the datagram arrived on. The
// reply has to leave from that address on hosts with more than one.
type Packet struct {
	Source netip.AddrPort
	Local  netip.Addr
}

type PacketSocket interface {
	ReadPacket(buf []byte) (int, Packet, error)
	WritePacket(buf []byte, to Packet) error
	Close() error
}

type UDPOptions struct {
	Dial func(ctx context.Context) (net.Conn, error)
	// Screen sees packets that belong to no session first. It keeps those that
	// are meant for the hub and may answer them.
	Screen       func(packet []byte, source netip.Addr) (reply []byte, handled bool)
	Allow        func(netip.Addr) bool
	OnOpen       func()
	OnReply      func()
	OnClose      func()
	OnError      func(error)
	Counter      *Counter
	MaxSessions  int
	MaxPerSource int
	Idle         time.Duration
	Unreplied    time.Duration
}

type UDP struct {
	socket PacketSocket
	opts   UDPOptions

	mu        sync.Mutex
	sessions  map[Packet]*udpSession
	perSource map[netip.Addr]int
	closed    bool
}

type udpSession struct {
	peer     Packet
	queue    chan []byte
	done     chan struct{}
	once     sync.Once
	replied  atomic.Bool
	activity atomic.Int64
}

func (s *udpSession) touch() { s.activity.Store(time.Now().UnixNano()) }
func (s *udpSession) stop()  { s.once.Do(func() { close(s.done) }) }

func NewUDP(socket PacketSocket, opts UDPOptions) *UDP {
	if opts.MaxSessions <= 0 {
		opts.MaxSessions = UDPMaxSessions
	}
	if opts.MaxPerSource <= 0 {
		opts.MaxPerSource = udpMaxPerSource
	}
	if opts.Idle <= 0 {
		opts.Idle = udpIdleTimeout
	}
	if opts.Unreplied <= 0 {
		opts.Unreplied = udpUnrepliedTime
	}
	if opts.Counter == nil {
		opts.Counter = &Counter{}
	}
	return &UDP{
		socket:    socket,
		opts:      opts,
		sessions:  make(map[Packet]*udpSession),
		perSource: make(map[netip.Addr]int),
	}
}

func (u *UDP) Serve() error {
	buf := make([]byte, maxDatagram)
	for {
		n, peer, err := u.socket.ReadPacket(buf)
		if err != nil {
			if u.isClosed() || errors.Is(err, net.ErrClosed) {
				return net.ErrClosed
			}
			var netErr net.Error
			if errors.As(err, &netErr) && !netErr.Timeout() {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			return err
		}
		session := u.existing(peer)
		if session == nil && u.opts.Screen != nil {
			if reply, handled := u.opts.Screen(buf[:n], peer.Source.Addr()); handled {
				if reply != nil {
					_ = u.socket.WritePacket(reply, peer)
				}
				continue
			}
		}
		if session == nil {
			session = u.open(peer)
		}
		if session == nil {
			continue
		}
		packet := append([]byte(nil), buf[:n]...)
		select {
		case session.queue <- packet:
		default:
		}
	}
}

func (u *UDP) isClosed() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.closed
}

func (u *UDP) existing(peer Packet) *udpSession {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.sessions[peer]
}

func (u *UDP) open(peer Packet) *udpSession {
	source := peer.Source.Addr()
	if u.opts.Allow != nil && !u.opts.Allow(source) {
		return nil
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed || len(u.sessions) >= u.opts.MaxSessions || u.perSource[source] >= u.opts.MaxPerSource {
		return nil
	}
	session := &udpSession{peer: peer, queue: make(chan []byte, sessionQueue), done: make(chan struct{})}
	session.touch()
	u.sessions[peer] = session
	u.perSource[source]++
	go u.run(session)
	return session
}

func (u *UDP) remove(session *udpSession) {
	source := session.peer.Source.Addr()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.sessions[session.peer] != session {
		return
	}
	delete(u.sessions, session.peer)
	if u.perSource[source]--; u.perSource[source] <= 0 {
		delete(u.perSource, source)
	}
}

func (u *UDP) run(session *udpSession) {
	if u.opts.OnOpen != nil {
		u.opts.OnOpen()
	}
	defer func() {
		session.stop()
		u.remove(session)
		if u.opts.OnClose != nil {
			u.opts.OnClose()
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	upstream, err := u.opts.Dial(ctx)
	cancel()
	if err != nil {
		if u.opts.OnError != nil {
			u.opts.OnError(err)
		}
		return
	}
	defer upstream.Close()

	go func() {
		defer upstream.Close()
		for {
			select {
			case <-session.done:
				return
			case packet := <-session.queue:
				session.touch()
				if _, err := upstream.Write(packet); err != nil {
					session.stop()
					return
				}
				u.opts.Counter.Rx.Add(int64(len(packet)))
			}
		}
	}()

	buf := make([]byte, maxDatagram)
	for {
		idle := u.opts.Unreplied
		if session.replied.Load() {
			idle = u.opts.Idle
		}
		_ = upstream.SetReadDeadline(time.Now().Add(idle))
		n, err := upstream.Read(buf)
		if err != nil {
			quiet := time.Since(time.Unix(0, session.activity.Load()))
			if errors.Is(err, os.ErrDeadlineExceeded) && session.replied.Load() && quiet < idle {
				continue
			}
			if errors.Is(err, syscall.ECONNREFUSED) && u.opts.OnError != nil {
				u.opts.OnError(err)
			}
			return
		}
		if !session.replied.Swap(true) && u.opts.OnReply != nil {
			u.opts.OnReply()
		}
		session.touch()
		if err := u.socket.WritePacket(buf[:n], session.peer); err != nil {
			return
		}
		u.opts.Counter.Tx.Add(int64(n))
	}
}

// Recheck drops sessions whose source is no longer allowed.
func (u *UDP) Recheck(allowed func(netip.Addr) bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for key, session := range u.sessions {
		if !allowed(key.Source.Addr()) {
			session.stop()
		}
	}
}

func (u *UDP) Close() error {
	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		return nil
	}
	u.closed = true
	for _, session := range u.sessions {
		session.stop()
	}
	u.mu.Unlock()
	return u.socket.Close()
}
