package webterm

import (
	"context"
	"encoding/json"
	"net"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"portlyn/internal/domain"
)

type message struct {
	binary bool
	data   []byte
}

type session struct {
	gateway  *Gateway
	visit    Visit
	item     *domain.TerminalSession
	conn     *websocket.Conn
	cancel   context.CancelCauseFunc
	incoming chan message
	lastUsed atomic.Int64
	started  bool
	// machine is the service with the target that answered as its only one.
	machine atomic.Pointer[domain.Service]
}

func (s *session) active() { s.lastUsed.Store(time.Now().UnixNano()) }

// read is the only reader. Pings are answered while it waits. The end of the
// session must not cancel it: that would cut the connection before the page
// learns the reason.
func (s *session) read(ctx context.Context) {
	for {
		kind, data, err := s.conn.Read(context.WithoutCancel(ctx))
		if err != nil {
			s.cancel(ClosedByUser)
			return
		}
		select {
		case s.incoming <- message{binary: kind == websocket.MessageBinary, data: data}:
		case <-ctx.Done():
			return
		}
	}
}

func (s *session) next(ctx context.Context) (message, error) {
	select {
	case msg := <-s.incoming:
		return msg, nil
	case <-ctx.Done():
		return message{}, context.Cause(ctx)
	}
}

func (s *session) send(ctx context.Context, data []byte) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return s.write(ctx, websocket.MessageBinary, data)
}

// write gives a page that does not read little time once the session has to
// end. The end is only noted after the last write.
func (s *session) write(ctx context.Context, kind websocket.MessageType, data []byte) error {
	writeCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer stop()
	defer context.AfterFunc(ctx, func() { time.AfterFunc(lastWriteTimeout, stop) })()
	return s.conn.Write(writeCtx, kind, data)
}

func (s *session) tell(ctx context.Context, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.write(ctx, websocket.MessageText, data)
}

// watch ends the session when it is no longer wanted.
func (s *session) watch(ctx context.Context) {
	ticker := time.NewTicker(s.gateway.check)
	defer ticker.Stop()
	lastPing := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if time.Since(time.Unix(0, s.lastUsed.Load())) >= s.gateway.idle {
			s.cancel(Idle)
			return
		}
		checkCtx, stop := context.WithTimeout(ctx, storeTimeout)
		alive, err := s.gateway.Store.TouchSession(checkCtx, s.item.ID, time.Now().UTC())
		allowed := s.visit.Allowed(checkCtx, *s.machine.Load())
		stop()
		if err == nil && !alive {
			s.cancel(EndedByAdmin)
			return
		}
		if !allowed {
			s.cancel(AccessRemoved)
			return
		}
		if time.Since(lastPing) >= pingInterval {
			lastPing = time.Now()
			go s.ping(ctx)
		}
	}
}

func (s *session) ping(ctx context.Context) {
	pingCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), pingTimeout)
	defer stop()
	if err := s.conn.Ping(pingCtx); err != nil && ctx.Err() == nil {
		s.cancel(ConnectionLost)
	}
}

func (s *session) dial(ctx context.Context) (net.Conn, error) {
	conn, machine, err := s.gateway.dial(ctx, s.visit.Service)
	if err != nil {
		return nil, err
	}
	s.machine.Store(&machine)
	s.item.Target = targetName(machine)
	return conn, nil
}

// begin notes that the visitor is in.
func (s *session) begin(ctx context.Context, login string) {
	s.started = true
	s.item.Login = login
	if err := s.gateway.Store.SetTarget(ctx, s.item.ID, s.item.Target, login); err != nil {
		s.gateway.Logger.Warn("saving a terminal session failed", "error", err)
	}
	s.gateway.log(ctx, *s.item, "terminal_session_started", "")
}
