package main

import (
	"context"
	"log"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"portlyn/internal/relay"
)

type tunnelClient interface {
	ListenTCP(port int) (net.Listener, error)
}

type targetSpec struct {
	ListenPort int    `json:"listen_port"`
	LocalAddr  string `json:"local_addr"`
}

type forwarder struct {
	mu        sync.Mutex
	client    tunnelClient
	peers     *peerPolicy
	listeners map[int]*activeListener
}

type peerPolicy struct {
	hub     atomic.Pointer[netip.Addr]
	sources atomic.Pointer[[]netip.Addr]
}

func (p *peerPolicy) setHub(value string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	p.hub.Store(&addr)
	return true
}

func guessHubIP(tunnelIP netip.Addr, allowedIPs []string) (netip.Addr, bool) {
	for _, entry := range allowedIPs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(entry))
		if err != nil || prefix.Bits() >= prefix.Addr().BitLen()-1 || !prefix.Contains(tunnelIP) {
			continue
		}
		hub := prefix.Masked().Addr().Next()
		if hub == tunnelIP {
			return netip.Addr{}, false
		}
		return hub, true
	}
	return netip.Addr{}, false
}

func (p *peerPolicy) setSources(values []string) {
	out := make([]netip.Addr, 0, len(values))
	for _, value := range values {
		if addr, err := netip.ParseAddr(strings.TrimSpace(value)); err == nil {
			out = append(out, addr.Unmap())
		}
	}
	p.sources.Store(&out)
}

func (p *peerPolicy) isHub(addr netip.Addr) bool {
	hub := p.hub.Load()
	return hub != nil && addr.IsValid() && *hub == addr.Unmap()
}

func (p *peerPolicy) allowSubnetSource(addr netip.Addr) bool {
	if p.isHub(addr) {
		return true
	}
	sources := p.sources.Load()
	if sources == nil {
		return false
	}
	addr = addr.Unmap()
	for _, allowed := range *sources {
		if allowed == addr {
			return true
		}
	}
	return false
}

func remoteAddrOf(conn net.Conn) netip.Addr {
	if conn == nil || conn.RemoteAddr() == nil {
		return netip.Addr{}
	}
	if tcp, ok := conn.RemoteAddr().(*net.TCPAddr); ok {
		return tcp.AddrPort().Addr().Unmap()
	}
	parsed, err := netip.ParseAddrPort(conn.RemoteAddr().String())
	if err != nil {
		return netip.Addr{}
	}
	return parsed.Addr().Unmap()
}

type activeListener struct {
	listener net.Listener

	mu sync.Mutex
	// localAddr changes in place, the tunnel keeps a closed port busy for a while.
	localAddr string
	conns     map[net.Conn]struct{}
	closed    bool
}

func (a *activeListener) target() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.localAddr
}

// moveTo ends the connections to the old address. The hub keeps them open for
// its next requests, and by then the address may belong to another container.
func (a *activeListener) moveTo(localAddr string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.localAddr = localAddr
	a.closeConns()
}

func (a *activeListener) close() {
	_ = a.listener.Close()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	a.closeConns()
}

func (a *activeListener) closeConns() {
	for conn := range a.conns {
		_ = conn.Close()
	}
}

func (a *activeListener) relay(conn net.Conn) {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		_ = conn.Close()
		return
	}
	if a.conns == nil {
		a.conns = make(map[net.Conn]struct{})
	}
	a.conns[conn] = struct{}{}
	localAddr := a.localAddr
	a.mu.Unlock()

	handleConn(conn, localAddr, relay.TCPIdleTimeout)

	a.mu.Lock()
	delete(a.conns, conn)
	a.mu.Unlock()
}

func newForwarder(client tunnelClient, peers *peerPolicy) *forwarder {
	return &forwarder{client: client, peers: peers, listeners: make(map[int]*activeListener)}
}

func (f *forwarder) reconcile(targets []targetSpec) {
	f.mu.Lock()
	defer f.mu.Unlock()

	desired := make(map[int]string, len(targets))
	for _, t := range targets {
		if t.ListenPort <= 0 || t.LocalAddr == "" {
			continue
		}
		desired[t.ListenPort] = t.LocalAddr
	}

	for port, active := range f.listeners {
		local, ok := desired[port]
		if !ok {
			active.close()
			delete(f.listeners, port)
		} else if local != active.target() {
			active.moveTo(local)
			log.Printf("forwarder: tunnel port %d -> %s", port, local)
		}
	}

	for port, local := range desired {
		if _, ok := f.listeners[port]; ok {
			continue
		}
		ln, err := f.client.ListenTCP(port)
		if err != nil {
			log.Printf("forwarder: listen on tunnel port %d failed: %v", port, err)
			continue
		}
		active := &activeListener{listener: ln, localAddr: local}
		f.listeners[port] = active
		go f.accept(active)
		log.Printf("forwarder: tunnel port %d -> %s", port, local)
	}
}

func (f *forwarder) accept(active *activeListener) {
	for {
		conn, err := active.listener.Accept()
		if err != nil {
			return
		}
		if remote := remoteAddrOf(conn); !f.peers.isHub(remote) {
			log.Printf("forwarder: rejected relay connection from %s", remote)
			_ = conn.Close()
			continue
		}
		go active.relay(conn)
	}
}

func (f *forwarder) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for port, active := range f.listeners {
		active.close()
		delete(f.listeners, port)
	}
}

func handleConn(tunnelConn net.Conn, localAddr string, idle time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	local, err := dialLocal(ctx, "tcp", localAddr)
	cancel()
	if err != nil {
		log.Printf("forwarder: dial local %s failed: %v", localAddr, err)
		_ = tunnelConn.Close()
		return
	}
	relay.TCP(tunnelConn, local, idle, nil)
}
