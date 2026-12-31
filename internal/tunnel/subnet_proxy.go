package tunnel

import (
	"log"
	"net"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
	"gvisor.dev/gvisor/pkg/waiter"

	"portlyn/internal/relay"
)

type SubnetProxy struct {
	Subnets     []netip.Prefix
	Dial        DialFunc
	AllowSource func(netip.Addr) bool
	current     atomic.Pointer[[]netip.Prefix]
}

func (proxy *SubnetProxy) SetSubnets(subnets []netip.Prefix) {
	copied := append([]netip.Prefix(nil), subnets...)
	proxy.current.Store(&copied)
}

func (proxy *SubnetProxy) subnets() []netip.Prefix {
	if current := proxy.current.Load(); current != nil {
		return *current
	}
	return proxy.Subnets
}

func (proxy *SubnetProxy) permits(id stack.TransportEndpointID) bool {
	dst := netip.AddrFrom4(id.LocalAddress.As4())
	inSubnet := false
	for _, subnet := range proxy.subnets() {
		if subnet.Contains(dst) {
			inSubnet = true
			break
		}
	}
	if !inSubnet {
		return false
	}
	if proxy.AllowSource == nil {
		return true
	}
	src := netip.AddrFrom4(id.RemoteAddress.As4())
	if !proxy.AllowSource(src) {
		log.Printf("subnet proxy: rejected %s -> %s:%d, source has no access to this node", src, dst, id.LocalPort)
		return false
	}
	return true
}

func (n *NetStack) registerSubnetProxyHandlers(proxy *SubnetProxy) {
	dial := proxy.Dial
	if dial == nil {
		dial = net.Dial
	}
	tcpFwd := tcp.NewForwarder(n.stack, 0, 2048, func(req *tcp.ForwarderRequest) {
		id := req.ID()
		if !proxy.permits(id) {
			req.Complete(true)
			return
		}
		target := net.JoinHostPort(addrToIP(id.LocalAddress), strconv.Itoa(int(id.LocalPort)))
		var wq waiter.Queue
		ep, tErr := req.CreateEndpoint(&wq)
		if tErr != nil {
			req.Complete(true)
			return
		}
		req.Complete(false)
		go proxyTCP(gonet.NewTCPConn(&wq, ep), target, dial, relay.TCPIdleTimeout)
	})
	n.stack.SetTransportProtocolHandler(tcp.ProtocolNumber, tcpFwd.HandlePacket)

	udpFwd := udp.NewForwarder(n.stack, func(req *udp.ForwarderRequest) {
		id := req.ID()
		if !proxy.permits(id) {
			return
		}
		target := net.JoinHostPort(addrToIP(id.LocalAddress), strconv.Itoa(int(id.LocalPort)))
		var wq waiter.Queue
		ep, tErr := req.CreateEndpoint(&wq)
		if tErr != nil {
			return
		}
		go proxyUDP(gonet.NewUDPConn(&wq, ep), target, dial, relay.UDPIdleTimeout)
	})
	n.stack.SetTransportProtocolHandler(udp.ProtocolNumber, udpFwd.HandlePacket)
}

func addrToIP(addr tcpip.Address) string {
	return net.IP(addr.AsSlice()).String()
}

func proxyTCP(tunnelConn net.Conn, target string, dial DialFunc, idle time.Duration) {
	remote, err := dial("tcp", target)
	if err != nil {
		log.Printf("subnet proxy: dial tcp %s: %v", target, err)
		_ = tunnelConn.Close()
		return
	}
	relay.TCP(tunnelConn, remote, idle, nil)
}

func proxyUDP(tunnelConn net.Conn, target string, dial DialFunc, idle time.Duration) {
	remote, err := dial("udp", target)
	if err != nil {
		log.Printf("subnet proxy: dial udp %s: %v", target, err)
		_ = tunnelConn.Close()
		return
	}
	relay.Datagrams(tunnelConn, remote, idle, nil)
}
