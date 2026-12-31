package portforward

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/relay"
)

const (
	syncInterval      = 15 * time.Second
	dialTimeout       = 10 * time.Second
	maxTCPConnections = 4096
	maxTCPPerSource   = 256
)

const (
	StateListening = "listening"
	StatePending   = "pending"
	StateError     = "error"
	StateDisabled  = "disabled"
	StateLockdown  = "lockdown"
)

type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

type Options struct {
	List func(context.Context) ([]domain.PortForward, error)
	// Grants lists guests that may use ports which are closed to others.
	Grants     func(context.Context) ([]domain.PortGrant, error)
	DialTunnel DialFunc
	DialLocal  DialFunc
	Limits     limits.Checker
	ListenHost string
	Logger     *slog.Logger
	// Gateway is the Docker host as seen from inside of a container. It is
	// not valid when the hub runs without Docker.
	Gateway netip.Addr
}

type Denial struct {
	IP       string    `json:"ip"`
	Reason   string    `json:"reason"`
	Country  string    `json:"country,omitempty"`
	ASN      uint32    `json:"asn,omitempty"`
	Operator string    `json:"operator,omitempty"`
	At       time.Time `json:"at"`
}

type Status struct {
	State      string  `json:"state"`
	Error      string  `json:"error,omitempty"`
	Active     int64   `json:"active"`
	Total      int64   `json:"total"`
	Denied     int64   `json:"denied"`
	LastDenied *Denial `json:"last_denied,omitempty"`
	RxBytes    int64   `json:"rx_bytes"`
	TxBytes    int64   `json:"tx_bytes"`
	// Unpublished has the lines that are missing under ports in Compose.
	Unpublished []string `json:"unpublished,omitempty"`
}

type Manager struct {
	opts Options

	syncMu  sync.Mutex
	mu      sync.RWMutex
	runners map[uint]*runner
	shared  map[int]*hostListener
	stopped bool

	tickets ticketDesk
	docker  dockerCheck
	ended   ended
}

func New(opts Options) *Manager {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	return &Manager{
		opts:    opts,
		runners: make(map[uint]*runner),
		shared:  make(map[int]*hostListener),
		tickets: newTicketDesk(),
		docker:  newDockerCheck(),
	}
}

// Start polls as well, so other hubs on the same database pick up changes and
// a port that was busy is retried.
func (m *Manager) Start(ctx context.Context) {
	if err := m.Sync(ctx); err != nil {
		m.opts.Logger.Warn("port forwards: sync failed", "error", err)
	}
	go func() {
		ticker := time.NewTicker(syncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				m.stop()
				return
			case <-ticker.C:
				if err := m.Sync(ctx); err != nil && ctx.Err() == nil {
					m.opts.Logger.Warn("port forwards: sync failed", "error", err)
				}
			}
		}
	}()
}

func (m *Manager) Sync(ctx context.Context) error {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	items, err := m.opts.List(ctx)
	if err != nil {
		return err
	}
	grants, err := m.grants(ctx)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return nil
	}
	wanted := make(map[uint]domain.PortForward, len(items))
	for _, item := range items {
		if item.Enabled {
			wanted[item.ID] = item
		}
	}
	for id, current := range m.runners {
		item, ok := wanted[id]
		if !ok || current.key != keyOf(item) {
			current.close()
			m.ended.add(id, current.status())
			delete(m.runners, id)
		}
	}
	m.closeShared(wanted)
	for id, item := range wanted {
		current, ok := m.runners[id]
		if !ok {
			current = newRunner(m, item)
			m.runners[id] = current
		}
		current.update(item, grants[id])
		if item.Hostname == "" {
			current.listen()
		}
	}
	m.openShared(wanted)
	m.checkPublished()
	return nil
}

func (m *Manager) stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopped = true
	for id, current := range m.runners {
		current.close()
		m.ended.add(id, current.status())
		delete(m.runners, id)
	}
	m.closeShared(nil)
}

func (m *Manager) Status(id uint) Status {
	m.mu.RLock()
	current := m.runners[id]
	m.mu.RUnlock()
	if current == nil {
		return Status{State: StateDisabled}
	}
	return current.status()
}

type runnerKey struct {
	protocol      string
	listenPort    int
	portCount     int
	targetHost    string
	targetPort    int
	nodeID        uint
	tunnelIP      string
	tunnelPort    int
	proxyProtocol int
	hostname      string
}

func keyOf(item domain.PortForward) runnerKey {
	key := runnerKey{
		protocol:   item.Protocol,
		listenPort: item.ListenPort,
		portCount:  item.PortCount,
		targetHost: item.TargetHost,
		targetPort: item.TargetPort,
		hostname:   item.Hostname,
	}
	if item.ProxyProtocol {
		key.proxyProtocol = 2
		if item.ProxyProtocolVersion == 1 {
			key.proxyProtocol = 1
		}
	}
	if item.NodeID != nil {
		key.nodeID = *item.NodeID
		key.tunnelPort = item.TunnelPort
		if item.Node != nil {
			key.tunnelIP = item.Node.WGTunnelIP
		}
	}
	return key
}

type endpoint struct {
	protocol string
	offset   int
}

type runner struct {
	manager *Manager
	key     runnerKey

	mu          sync.Mutex
	closed      bool
	rules       limits.Rules
	joinOnly    bool
	grants      []domain.PortGrant
	published   map[endpoint]publication
	tcp         map[int]net.Listener
	udp         map[int]*relay.UDP
	conns       map[net.Conn]netip.Addr
	perSource   map[netip.Addr]int
	listenErrs  map[endpoint]string
	upstreamErr string
	active      int64
	total       int64
	denied      int64
	lastDenied  *Denial
	traffic     relay.Counter

	game gameProbe
}

func newRunner(m *Manager, item domain.PortForward) *runner {
	return &runner{
		manager:    m,
		key:        keyOf(item),
		rules:      rulesOf(item),
		joinOnly:   item.JoinRequired,
		tcp:        make(map[int]net.Listener),
		udp:        make(map[int]*relay.UDP),
		conns:      make(map[net.Conn]netip.Addr),
		perSource:  make(map[netip.Addr]int),
		listenErrs: make(map[endpoint]string),
		published:  make(map[endpoint]publication),
	}
}

func (r *runner) update(item domain.PortForward, grants []domain.PortGrant) {
	r.game.set(item.Game)
	r.mu.Lock()
	r.rules, r.joinOnly, r.grants = rulesOf(item), item.JoinRequired, grants
	rules := r.currentRules()
	allowed := func(addr netip.Addr) bool { return r.manager.opts.Limits.CheckRules(rules, addr) == "" }
	for conn, addr := range r.conns {
		if !allowed(addr) {
			_ = conn.Close()
		}
	}
	relays := make([]*relay.UDP, 0, len(r.udp))
	for _, item := range r.udp {
		relays = append(relays, item)
	}
	r.mu.Unlock()
	for _, item := range relays {
		item.Recheck(allowed)
	}
}

func (r *runner) listen() {
	for _, protocol := range (domain.PortForward{Protocol: r.key.protocol}).Protocols() {
		for offset := range r.key.portCount {
			r.listenOne(protocol, offset)
		}
	}
}

func (r *runner) listenOne(protocol string, offset int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	address := net.JoinHostPort(r.manager.opts.ListenHost, strconv.Itoa(r.key.listenPort+offset))
	var err error
	switch protocol {
	case domain.PortProtocolTCP:
		if r.tcp[offset] != nil {
			return
		}
		var listener net.Listener
		if listener, err = net.Listen("tcp", address); err == nil {
			r.tcp[offset] = listener
			go r.acceptTCP(listener, offset)
		}
	case domain.PortProtocolUDP:
		if r.udp[offset] != nil {
			return
		}
		var socket relay.PacketSocket
		if socket, err = relay.ListenUDP(address); err == nil {
			item := relay.NewUDP(socket, relay.UDPOptions{
				Dial:    func(ctx context.Context) (net.Conn, error) { return r.dial(ctx, "udp", offset) },
				Screen:  r.screen,
				Allow:   r.allow,
				OnOpen:  r.opened,
				OnReply: r.upstreamWorks,
				OnClose: r.finished,
				OnError: r.upstreamFailed,
				Counter: &r.traffic,
			})
			r.udp[offset] = item
			go r.serveUDP(item, offset)
		}
	}
	r.listened(protocol, offset, err)
}

// listened needs the lock.
func (r *runner) listened(protocol string, offset int, err error) {
	at := endpoint{protocol, offset}
	if err != nil {
		message := listenErrorText(protocol, r.key.listenPort+offset, err)
		if r.listenErrs[at] != message {
			r.manager.opts.Logger.Warn("port forward: listen failed", "protocol", protocol, "port", r.key.listenPort+offset, "error", err)
		}
		r.listenErrs[at] = message
		return
	}
	delete(r.listenErrs, at)
}

func listenErrorText(protocol string, port int, err error) string {
	where := strings.ToUpper(protocol) + " port " + strconv.Itoa(port)
	switch {
	case errors.Is(err, syscall.EADDRINUSE):
		return where + " is already in use on this host"
	case errors.Is(err, syscall.EACCES):
		return where + " needs more privileges"
	default:
		return where + " cannot be opened"
	}
}

func (r *runner) serveUDP(item *relay.UDP, offset int) {
	err := item.Serve()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.manager.opts.Logger.Warn("port forward: udp listener stopped", "port", r.key.listenPort+offset, "error", err)
	_ = item.Close()
	delete(r.udp, offset)
}

func (r *runner) acceptTCP(listener net.Listener, offset int) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		remote := addrPortOf(conn.RemoteAddr())
		if r.manager.isOwnConnection(remote.Addr()) {
			_ = conn.Close()
			continue
		}
		if reason := r.check(remote.Addr()); reason != "" {
			r.turnAway(conn, remote.Addr(), reason)
			continue
		}
		if !r.track(conn, remote.Addr()) {
			_ = conn.Close()
			continue
		}
		go func() {
			defer conn.Close()
			r.handleTCP(conn, remote, offset, nil)
		}()
	}
}

// handleTCP sends what was read from the client already as first. It returns
// false when the target did not take the connection.
func (r *runner) handleTCP(conn net.Conn, remote netip.AddrPort, offset int, first []byte) bool {
	defer r.untrack(conn, remote.Addr())
	r.opened()
	defer r.finished()

	ctx, cancel := context.WithTimeout(context.Background(), dialTimeout)
	upstream, err := r.dial(ctx, "tcp", offset)
	cancel()
	if err != nil {
		r.upstreamFailed(err)
		return false
	}
	defer upstream.Close()
	if r.key.proxyProtocol > 0 {
		first = append(relay.ProxyHeader(r.key.proxyProtocol, remote, addrPortOf(conn.LocalAddr())), first...)
	}
	if len(first) > 0 {
		if _, err := upstream.Write(first); err != nil {
			r.upstreamFailed(err)
			return false
		}
	}
	r.upstreamWorks()
	relay.TCP(conn, upstream, relay.TCPIdleTimeout, &r.traffic)
	return true
}

func (r *runner) dial(ctx context.Context, network string, offset int) (net.Conn, error) {
	switch {
	case r.key.nodeID == 0:
		return r.manager.opts.DialLocal(ctx, network, net.JoinHostPort(r.key.targetHost, strconv.Itoa(r.key.targetPort+offset)))
	case r.key.tunnelIP == "" || r.manager.opts.DialTunnel == nil:
		return nil, errors.New("node has no tunnel")
	default:
		return r.manager.opts.DialTunnel(ctx, network, net.JoinHostPort(r.key.tunnelIP, strconv.Itoa(r.key.tunnelPort+offset)))
	}
}

func (r *runner) upstreamWorks() {
	r.mu.Lock()
	r.upstreamErr = ""
	r.mu.Unlock()
}

func (r *runner) allow(addr netip.Addr) bool {
	reason := r.check(addr)
	if reason != "" {
		r.refused(reason, addr)
	}
	return reason == ""
}

func (r *runner) track(conn net.Conn, addr netip.Addr) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || len(r.conns) >= maxTCPConnections || r.perSource[addr] >= maxTCPPerSource {
		return false
	}
	r.conns[conn] = addr
	r.perSource[addr]++
	return true
}

func (r *runner) untrack(conn net.Conn, addr netip.Addr) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.conns, conn)
	if r.perSource[addr]--; r.perSource[addr] <= 0 {
		delete(r.perSource, addr)
	}
}

func (r *runner) opened() {
	r.mu.Lock()
	r.active++
	r.total++
	r.mu.Unlock()
}

func (r *runner) finished() {
	r.mu.Lock()
	r.active--
	r.mu.Unlock()
}

func (r *runner) upstreamFailed(err error) {
	message := "target is not reachable"
	var guard *BlockedTargetError
	switch {
	case errors.As(err, &guard):
		message = guard.Error()
	case errors.Is(err, syscall.ECONNREFUSED):
		message = "target refused the connection"
	}
	r.mu.Lock()
	changed := r.upstreamErr != message
	r.upstreamErr = message
	r.mu.Unlock()
	if changed {
		r.manager.opts.Logger.Warn("port forward: target failed", "port", r.key.listenPort, "error", err)
	}
}

func (r *runner) status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	status := Status{
		State:       StateListening,
		Unpublished: r.missingLines(),
		Active:      r.active,
		Total:       r.total,
		Denied:      r.denied,
		LastDenied:  r.lastDenied,
		RxBytes:     r.traffic.Rx.Load(),
		TxBytes:     r.traffic.Tx.Load(),
	}
	for _, protocol := range []string{domain.PortProtocolTCP, domain.PortProtocolUDP} {
		for offset := range r.key.portCount {
			if message := r.listenErrs[endpoint{protocol, offset}]; message != "" {
				status.State, status.Error = StateError, message
				return status
			}
		}
	}
	if r.upstreamErr != "" {
		status.State, status.Error = StateError, r.upstreamErr
	}
	return status
}

func (r *runner) close() {
	r.mu.Lock()
	r.closed = true
	listeners, relays := r.tcp, r.udp
	conns := make([]net.Conn, 0, len(r.conns))
	for conn := range r.conns {
		conns = append(conns, conn)
	}
	r.mu.Unlock()
	for _, listener := range listeners {
		_ = listener.Close()
	}
	for _, item := range relays {
		_ = item.Close()
	}
	for _, conn := range conns {
		_ = conn.Close()
	}
}

func addrPortOf(addr net.Addr) netip.AddrPort {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		return netip.AddrPort{}
	}
	ap := tcp.AddrPort()
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
}
