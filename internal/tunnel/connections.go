package tunnel

import (
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/waiter"
)

const (
	listenBacklog     = 128
	keepaliveInterval = 15 * time.Second
)

// watchedEndpoint finds out when the other side is gone. Phones lose the
// network without a word, their open connections would stay forever.
type watchedEndpoint struct {
	tcpip.Endpoint
	every time.Duration
}

func (e watchedEndpoint) Accept(peer *tcpip.FullAddress) (tcpip.Endpoint, *waiter.Queue, tcpip.Error) {
	accepted, queue, err := e.Endpoint.Accept(peer)
	if err != nil {
		return nil, nil, err
	}
	idle, interval := tcpip.KeepaliveIdleOption(e.every), tcpip.KeepaliveIntervalOption(e.every)
	_ = accepted.SetSockOpt(&idle)
	_ = accepted.SetSockOpt(&interval)
	accepted.SocketOptions().SetKeepAlive(true)
	return accepted, queue, nil
}

func (n *NetStack) ListenTCP(port int) (net.Listener, error) {
	if port < 0 || port > math.MaxUint16 {
		return nil, fmt.Errorf("port %d does not exist", port)
	}
	var queue waiter.Queue
	endpoint, err := n.stack.NewEndpoint(tcp.ProtocolNumber, ipv4.ProtocolNumber, &queue)
	if err == nil {
		if err = endpoint.Bind(tcpip.FullAddress{NIC: nicID, Addr: n.listenAddr, Port: uint16(port)}); err == nil {
			err = endpoint.Listen(listenBacklog)
		}
		if err != nil {
			endpoint.Close()
		}
	}
	if err != nil {
		return nil, &net.OpError{Op: "listen", Net: "tcp", Err: errors.New(err.String())}
	}
	return gonet.NewTCPListener(n.stack, &queue, watchedEndpoint{endpoint, n.keepalive}), nil
}

// dropConnections ends what is still open with these addresses. The next peer
// that gets one of them must not receive the rest.
func (n *NetStack) dropConnections(addresses []netip.Addr) {
	for _, endpoint := range n.stack.RegisteredEndpoints() {
		described, ok := endpoint.(interface{ Info() tcpip.EndpointInfo })
		if !ok {
			continue
		}
		info, ok := described.Info().(*stack.TransportEndpointInfo)
		if !ok {
			continue
		}
		if remote, ok := netip.AddrFromSlice(info.ID.RemoteAddress.AsSlice()); ok && slices.Contains(addresses, remote) {
			endpoint.Abort()
		}
	}
}
