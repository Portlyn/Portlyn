// Package webterm opens SSH and VNC sessions for visitors in the browser.
package webterm

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"portlyn/internal/audit"
	"portlyn/internal/domain"
)

const (
	// closeCode goes with every end that has a reason for the page.
	closeCode = websocket.StatusCode(4000)

	maxSessionsPerUser = 10
	maxSessions        = 200
	idleLimit          = 30 * time.Minute
	checkInterval      = 5 * time.Second
	pingInterval       = 30 * time.Second
	pingTimeout        = 60 * time.Second
	abandonedAfter     = time.Minute
	messageLimit       = 1 << 20
	storeTimeout       = 5 * time.Second
	dialTimeout        = 30 * time.Second
	writeTimeout       = 30 * time.Second
	lastWriteTimeout   = 2 * time.Second
	loginTimeout       = 2 * time.Minute
)

// Reason tells the page why a session ended. The page has the words for it.
type Reason string

func (r Reason) Error() string { return string(r) }

const (
	Exited            Reason = "exited"
	ClosedByUser      Reason = "closed"
	EndedByAdmin      Reason = "ended_by_admin"
	AccessRemoved     Reason = "access_removed"
	Lockdown          Reason = "lockdown"
	Idle              Reason = "idle"
	HubStopped        Reason = "hub_stopped"
	TooManySessions   Reason = "too_many_sessions"
	Failed            Reason = "failed"
	Unreachable       Reason = "target_unreachable"
	Refused           Reason = "target_refused"
	Blocked           Reason = "target_blocked"
	Waking            Reason = "target_waking"
	NodeOffline       Reason = "node_offline"
	ConnectionLost    Reason = "connection_lost"
	WrongProtocol     Reason = "wrong_protocol"
	LoginFailed       Reason = "login_failed"
	LoginTimeout      Reason = "login_timeout"
	KeyUnreadable     Reason = "key_unreadable"
	PassphraseWrong   Reason = "passphrase_wrong"
	ShellRefused      Reason = "shell_refused"
	HostKeyUnknown    Reason = "host_key_unknown"
	HostKeyChanged    Reason = "host_key_changed"
	HostKeyNotTrusted Reason = "host_key_declined"
)

// Store keeps what all hubs on one database have to know.
type Store interface {
	CreateSession(ctx context.Context, item *domain.TerminalSession) error
	CountSessions(ctx context.Context, userID uint) (int64, error)
	SetTarget(ctx context.Context, id uint, target, login string) error
	TouchSession(ctx context.Context, id uint, now time.Time) (bool, error)
	DeleteSession(ctx context.Context, id uint) (bool, error)
	AbandonedSessions(ctx context.Context, before time.Time) ([]domain.TerminalSession, error)
	HostKeyStore
}

type Options struct {
	Store  Store
	Audit  *audit.Logger
	Logger *slog.Logger
	// Dial connects to the first target of a service that answers, over its node
	// if it has one, and returns the service as if that target was its only one.
	Dial func(ctx context.Context, service domain.Service) (net.Conn, domain.Service, error)

	idle, check time.Duration
}

type Gateway struct {
	Options
	mu     sync.Mutex
	live   map[uint]context.CancelCauseFunc
	closed bool
	done   sync.WaitGroup
}

// Visit is a request that already passed the access checks of the service.
type Visit struct {
	Service    domain.Service
	User       domain.User
	RemoteAddr string
	// Refused repeats the access checks while a session with this machine runs.
	// It is empty for as long as the session may go on.
	Refused func(ctx context.Context, machine domain.Service) Reason
}

func New(options Options) *Gateway {
	if options.idle == 0 {
		options.idle = idleLimit
	}
	if options.check == 0 {
		options.check = checkInterval
	}
	if options.Logger == nil {
		options.Logger = slog.New(slog.DiscardHandler)
	}
	return &Gateway{Options: options, live: map[uint]context.CancelCauseFunc{}}
}

// Start removes sessions of hubs that stopped without cleaning up.
func (g *Gateway) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(abandonedAfter)
		defer ticker.Stop()
		for {
			g.removeAbandoned(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// Shutdown ends all sessions and waits until their end is in the audit log.
func (g *Gateway) Shutdown() {
	g.mu.Lock()
	g.closed = true
	for _, cancel := range g.live {
		cancel(HubStopped)
	}
	g.mu.Unlock()
	g.done.Wait()
}

// End closes a session of this hub at once. Other hubs notice by themselves.
func (g *Gateway) End(id uint) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if cancel := g.live[id]; cancel != nil {
		cancel(EndedByAdmin)
	}
}

func (g *Gateway) removeAbandoned(ctx context.Context) {
	items, err := g.Store.AbandonedSessions(ctx, time.Now().UTC().Add(-abandonedAfter))
	if err != nil {
		if ctx.Err() == nil {
			g.Logger.Warn("reading abandoned terminal sessions failed", "error", err)
		}
		return
	}
	for _, item := range items {
		if removed, err := g.Store.DeleteSession(ctx, item.ID); err == nil && removed {
			g.log(ctx, item, "terminal_session_ended", HubStopped)
		}
	}
}

// Serve runs one session for as long as the browser stays connected.
func (g *Gateway) Serve(w http.ResponseWriter, r *http.Request, visit Visit) {
	if !sameOrigin(r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	conn.SetReadLimit(messageLimit)
	ctx, cancel := context.WithCancelCause(context.WithoutCancel(r.Context()))
	defer cancel(nil)

	item, err := g.register(ctx, visit, cancel)
	if err != nil {
		_ = conn.Close(closeCode, string(reasonOf(err)))
		return
	}

	session := &session{gateway: g, visit: visit, item: item, conn: conn, cancel: cancel, incoming: make(chan message)}
	session.machine.Store(&visit.Service)
	session.active()
	go session.read(ctx)
	go session.watch(ctx)
	if visit.Service.Kind() == domain.ServiceKindVNC {
		err = session.runVNC(ctx)
	} else {
		err = session.runSSH(ctx)
	}
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	reason := reasonOf(err)
	if reason == Failed {
		g.Logger.Warn("terminal session failed", "service_id", item.ServiceID, "error", err)
	}
	g.unregister(ctx, session, reason)
	g.done.Done()
	_ = conn.Close(closeCode, string(reason))
	_ = conn.CloseNow()
}

func (g *Gateway) register(ctx context.Context, visit Visit, cancel context.CancelCauseFunc) (*domain.TerminalSession, error) {
	ctx, stop := context.WithTimeout(ctx, storeTimeout)
	defer stop()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, HubStopped
	}
	if len(g.live) >= maxSessions {
		return nil, TooManySessions
	}
	count, err := g.Store.CountSessions(ctx, visit.User.ID)
	if err != nil {
		return nil, err
	}
	if count >= maxSessionsPerUser {
		return nil, TooManySessions
	}
	now := time.Now().UTC()
	item := &domain.TerminalSession{
		ServiceID:   visit.Service.ID,
		ServiceName: visit.Service.Name,
		Kind:        visit.Service.Kind(),
		Target:      targetName(visit.Service),
		UserID:      visit.User.ID,
		UserEmail:   visit.User.Email,
		RemoteAddr:  visit.RemoteAddr,
		StartedAt:   now,
		SeenAt:      now,
	}
	if err := g.Store.CreateSession(ctx, item); err != nil {
		return nil, err
	}
	g.live[item.ID] = cancel
	g.done.Add(1)
	return item, nil
}

func (g *Gateway) unregister(ctx context.Context, s *session, reason Reason) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer stop()
	g.mu.Lock()
	delete(g.live, s.item.ID)
	g.mu.Unlock()
	removed, err := g.Store.DeleteSession(ctx, s.item.ID)
	if err != nil {
		g.Logger.Warn("removing a terminal session failed", "error", err)
	}
	switch {
	case s.started && (removed || err != nil):
		g.log(ctx, *s.item, "terminal_session_ended", reason)
	case !s.started && reason != ClosedByUser:
		g.log(ctx, *s.item, "terminal_session_refused", reason)
	}
}

func (g *Gateway) log(ctx context.Context, item domain.TerminalSession, action string, reason Reason) {
	if g.Audit == nil {
		return
	}
	details := map[string]any{
		"session_id":   item.ID,
		"service_name": item.ServiceName,
		"kind":         item.Kind,
		"target":       item.Target,
		"user_email":   item.UserEmail,
		"remote_addr":  item.RemoteAddr,
	}
	if item.Login != "" {
		details["login"] = item.Login
	}
	if reason != "" {
		details["reason"] = string(reason)
		details["started_at"] = item.StartedAt
		details["duration_seconds"] = int(time.Since(item.StartedAt).Seconds())
	}
	if err := g.Audit.Log(ctx, &item.UserID, action, "service", &item.ServiceID, details); err != nil {
		g.Logger.Warn("terminal session missing in the audit log", "error", err)
	}
}

// targetName is what people read about the target.
func targetName(service domain.Service) string {
	if service.Node != nil {
		return targetAddress(service) + " on " + service.Node.Name
	}
	return targetAddress(service)
}

// HostKeyTarget identifies the machine a host key belongs to. The same address
// behind another node is another machine.
func HostKeyTarget(service domain.Service) string {
	if service.NodeID != nil {
		return targetAddress(service) + " on node " + strconv.FormatUint(uint64(*service.NodeID), 10)
	}
	return targetAddress(service)
}

func hostKeyTargets(service domain.Service) []string {
	var out []string
	for _, target := range service.AllTargets() {
		out = append(out, HostKeyTarget(service.At(target)))
	}
	return out
}

func targetAddress(service domain.Service) string {
	parsed, err := url.Parse(strings.TrimSpace(service.TargetURL))
	if err != nil {
		return ""
	}
	return net.JoinHostPort(parsed.Hostname(), domain.TargetPort(parsed))
}

// sameOrigin insists on an Origin header, browsers always send one here.
func sameOrigin(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && (origin.Scheme == "https" || origin.Scheme == "http") && strings.EqualFold(origin.Host, r.Host)
}

func reasonOf(err error) Reason {
	var reason Reason
	if errors.As(err, &reason) {
		return reason
	}
	if err == nil {
		return Exited
	}
	return Failed
}
