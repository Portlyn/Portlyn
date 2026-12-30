package main

import (
	"context"
	"io"
	"log"
	"net"
	"time"

	"portlyn/internal/relay"
)

type portForwardClient interface {
	tunnelClient
	ListenUDP(port int) (net.PacketConn, error)
}

type portForwardSpec struct {
	Protocol   string `json:"protocol"`
	ListenPort int    `json:"listen_port"`
	LocalAddr  string `json:"local_addr"`
}

type portForwardKey struct {
	protocol string
	port     int
}

type activePortForward struct {
	localAddr string
	closer    io.Closer
}

// portForwards relays raw TCP and UDP ports from the hub to local targets.
type portForwards struct {
	client portForwardClient
	peers  *peerPolicy
	active map[portForwardKey]activePortForward
}

func newPortForwards(client portForwardClient, peers *peerPolicy) *portForwards {
	return &portForwards{client: client, peers: peers, active: make(map[portForwardKey]activePortForward)}
}

func (p *portForwards) reconcile(specs []portForwardSpec) {
	wanted := make(map[portForwardKey]string, len(specs))
	for _, spec := range specs {
		if spec.ListenPort > 0 && spec.LocalAddr != "" {
			wanted[portForwardKey{spec.Protocol, spec.ListenPort}] = spec.LocalAddr
		}
	}
	for key, current := range p.active {
		if wanted[key] != current.localAddr {
			_ = current.closer.Close()
			delete(p.active, key)
		}
	}
	for key, localAddr := range wanted {
		if _, ok := p.active[key]; ok {
			continue
		}
		closer, err := p.open(key, localAddr)
		if err != nil {
			log.Printf("port forward: listen on tunnel %s port %d failed: %v", key.protocol, key.port, err)
			continue
		}
		if closer == nil {
			continue
		}
		p.active[key] = activePortForward{localAddr: localAddr, closer: closer}
		log.Printf("port forward: tunnel %s port %d -> %s", key.protocol, key.port, localAddr)
	}
}

func (p *portForwards) open(key portForwardKey, localAddr string) (io.Closer, error) {
	switch key.protocol {
	case "tcp":
		listener, err := p.client.ListenTCP(key.port)
		if err != nil {
			return nil, err
		}
		go p.acceptTCP(listener, localAddr)
		return listener, nil
	case "udp":
		conn, err := p.client.ListenUDP(key.port)
		if err != nil {
			return nil, err
		}
		item := relay.NewUDP(relay.NewSocket(conn), relay.UDPOptions{
			Dial:         func(ctx context.Context) (net.Conn, error) { return dialLocal(ctx, "udp", localAddr) },
			Allow:        p.peers.isHub,
			MaxPerSource: relay.UDPMaxSessions,
		})
		go func() { _ = item.Serve() }()
		return item, nil
	default:
		return nil, nil
	}
}

func (p *portForwards) acceptTCP(listener net.Listener, localAddr string) {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		if remote := remoteAddrOf(conn); !p.peers.isHub(remote) {
			log.Printf("port forward: rejected connection from %s", remote)
			_ = conn.Close()
			continue
		}
		go func() {
			defer conn.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			local, err := dialLocal(ctx, "tcp", localAddr)
			cancel()
			if err != nil {
				log.Printf("port forward: dial %s: %v", localAddr, err)
				return
			}
			relay.TCP(conn, local, relay.TCPIdleTimeout, nil)
		}()
	}
}

func (p *portForwards) stop() {
	for key, current := range p.active {
		_ = current.closer.Close()
		delete(p.active, key)
	}
}

func dialLocal(ctx context.Context, network, address string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, network, address)
}
