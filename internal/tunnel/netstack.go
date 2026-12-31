package tunnel

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"golang.zx2c4.com/wireguard/tun"
	"gvisor.dev/gvisor/pkg/buffer"
	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/adapters/gonet"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/link/channel"
	"gvisor.dev/gvisor/pkg/tcpip/network/ipv4"
	"gvisor.dev/gvisor/pkg/tcpip/stack"
	"gvisor.dev/gvisor/pkg/tcpip/transport/icmp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
	"gvisor.dev/gvisor/pkg/tcpip/transport/udp"
)

const (
	nicID = 1

	// DefaultMTU leaves room for the 60 bytes of WireGuard on DS-Lite lines
	// behind PPPoE, which carry 1452 bytes.
	DefaultMTU = 1380
)

type DialFunc func(network, address string) (net.Conn, error)

type PacketFilter func(src, dst netip.Addr) bool

type NetStack struct {
	ep             *channel.Endpoint
	stack          *stack.Stack
	events         chan tun.Event
	incomingPacket chan *buffer.View
	closed         chan struct{}
	closeOnce      sync.Once
	mtu            int
	listenAddr     tcpip.Address
	inboundFilter  atomic.Pointer[PacketFilter]
	forwarding     atomic.Bool
}

func CreateNetStack(localAddrs []netip.Addr, mtu int) (tun.Device, *NetStack, error) {
	return CreateNetStackWithProxy(localAddrs, mtu, nil)
}

func CreateNetStackWithProxy(localAddrs []netip.Addr, mtu int, proxy *SubnetProxy) (tun.Device, *NetStack, error) {
	opts := stack.Options{
		NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
		TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol, icmp.NewProtocol4},
		HandleLocal:        false,
	}
	dev := &NetStack{
		ep:             channel.New(1024, uint32(mtu), ""),
		stack:          stack.New(opts),
		events:         make(chan tun.Event, 10),
		incomingPacket: make(chan *buffer.View, 256),
		closed:         make(chan struct{}),
		mtu:            mtu,
	}
	sackEnabled := tcpip.TCPSACKEnabled(true)
	if err := dev.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &sackEnabled); err != nil {
		return nil, nil, fmt.Errorf("enable TCP SACK: %v", err)
	}
	// With RACK, transfers crawl for seconds after a short outage.
	lossDetection := tcpip.TCPRecovery(0)
	if err := dev.stack.SetTransportProtocolOption(tcp.ProtocolNumber, &lossDetection); err != nil {
		return nil, nil, fmt.Errorf("disable TCP RACK: %v", err)
	}
	if proxy != nil {
		dev.registerSubnetProxyHandlers(proxy)
	}
	dev.ep.AddNotify(dev)
	if err := dev.stack.CreateNIC(nicID, dev.ep); err != nil {
		return nil, nil, fmt.Errorf("CreateNIC: %v", err)
	}
	if proxy != nil {
		if err := dev.stack.SetPromiscuousMode(nicID, true); err != nil {
			return nil, nil, fmt.Errorf("set promiscuous: %v", err)
		}
		if err := dev.stack.SetSpoofing(nicID, true); err != nil {
			return nil, nil, fmt.Errorf("set spoofing: %v", err)
		}
	}
	for _, ip := range localAddrs {
		if !ip.Is4() {
			continue
		}
		protoAddr := tcpip.ProtocolAddress{
			Protocol:          ipv4.ProtocolNumber,
			AddressWithPrefix: tcpip.AddrFromSlice(ip.AsSlice()).WithPrefix(),
		}
		if err := dev.stack.AddProtocolAddress(nicID, protoAddr, stack.AddressProperties{}); err != nil {
			return nil, nil, fmt.Errorf("AddProtocolAddress(%v): %v", ip, err)
		}
		if dev.listenAddr.BitLen() == 0 {
			dev.listenAddr = protoAddr.AddressWithPrefix.Address
		}
	}
	dev.stack.AddRoute(tcpip.Route{Destination: header.IPv4EmptySubnet, NIC: nicID})

	dev.events <- tun.EventUp
	return dev, dev, nil
}

func (n *NetStack) Stack() *stack.Stack {
	return n.stack
}

func (n *NetStack) Name() (string, error) { return "portlyn", nil }
func (n *NetStack) File() *os.File        { return nil }
func (n *NetStack) Events() <-chan tun.Event {
	return n.events
}
func (n *NetStack) MTU() (int, error) { return n.mtu, nil }
func (n *NetStack) BatchSize() int    { return 1 }

func (n *NetStack) Read(buf [][]byte, sizes []int, offset int) (int, error) {
	var view *buffer.View
	select {
	case view = <-n.incomingPacket:
	case <-n.closed:
		return 0, os.ErrClosed
	}
	for count := 0; ; {
		size, err := view.Read(buf[count][offset:])
		view.Release()
		if err != nil {
			return count, err
		}
		sizes[count] = size
		count++
		if count == len(buf) {
			return count, nil
		}
		select {
		case view = <-n.incomingPacket:
		default:
			return count, nil
		}
	}
}

func (n *NetStack) Write(buf [][]byte, offset int) (int, error) {
	for _, b := range buf {
		packet := b[offset:]
		if len(packet) == 0 {
			continue
		}
		if packet[0]>>4 != 4 {
			return 0, syscall.EAFNOSUPPORT
		}
		if !n.allowInbound(packet) {
			continue
		}
		if n.forwarding.Load() && len(packet) >= header.IPv4MinimumSize && header.IPv4(packet).DestinationAddress() != n.listenAddr {
			n.forward(packet)
			continue
		}
		pkb := stack.NewPacketBuffer(stack.PacketBufferOptions{Payload: buffer.MakeWithData(packet)})
		n.ep.InjectInbound(header.IPv4ProtocolNumber, pkb)
		pkb.DecRef()
	}
	return len(buf), nil
}

func (n *NetStack) SetInboundFilter(filter PacketFilter) {
	if filter == nil {
		n.inboundFilter.Store(nil)
		return
	}
	n.inboundFilter.Store(&filter)
}

func (n *NetStack) allowInbound(packet []byte) bool {
	filter := n.inboundFilter.Load()
	if filter == nil {
		return true
	}
	if len(packet) < header.IPv4MinimumSize {
		return false
	}
	ip := header.IPv4(packet)
	src := netip.AddrFrom4(ip.SourceAddress().As4())
	dst := netip.AddrFrom4(ip.DestinationAddress().As4())
	return (*filter)(src, dst)
}

func (n *NetStack) WriteNotify() {
	pkt := n.ep.Read()
	if pkt == nil {
		return
	}
	view := pkt.ToView()
	pkt.DecRef()
	select {
	case n.incomingPacket <- view:
	case <-n.closed:
	}
}

func (n *NetStack) Close() error {
	n.closeOnce.Do(func() {
		close(n.closed)
		n.stack.RemoveNIC(nicID)
		n.stack.Close()
		n.ep.Close()
		close(n.events)
	})
	return nil
}

func (n *NetStack) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, sport, err := net.SplitHostPort(address)
	if err != nil {
		return nil, &net.OpError{Op: "dial", Err: err}
	}
	port, err := strconv.Atoi(sport)
	if err != nil || port < 0 || port > 65535 {
		return nil, &net.OpError{Op: "dial", Err: fmt.Errorf("invalid port %q", sport)}
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return nil, &net.OpError{Op: "dial", Err: fmt.Errorf("netstack dial requires an ip host: %w", err)}
	}
	full := tcpip.FullAddress{NIC: nicID, Addr: tcpip.AddrFromSlice(ip.AsSlice()), Port: uint16(port)}
	if strings.HasPrefix(network, "udp") {
		return gonet.DialUDP(n.stack, nil, &full, ipv4.ProtocolNumber)
	}
	return gonet.DialContextTCP(ctx, n.stack, full, ipv4.ProtocolNumber)
}

func (n *NetStack) ListenTCP(port int) (net.Listener, error) {
	full := tcpip.FullAddress{NIC: nicID, Addr: n.listenAddr, Port: uint16(port)}
	return gonet.ListenTCP(n.stack, full, ipv4.ProtocolNumber)
}

func (n *NetStack) ListenUDP(port int) (net.PacketConn, error) {
	full := tcpip.FullAddress{NIC: nicID, Addr: n.listenAddr, Port: uint16(port)}
	return gonet.DialUDP(n.stack, &full, nil, ipv4.ProtocolNumber)
}

// EnableForwarding passes packets for other peers on.
func (n *NetStack) EnableForwarding() {
	n.forwarding.Store(true)
}

// forward sends a packet back into the tunnel, where the device picks the peer
// by its address. The forwarding of gVisor reads from packets it has already
// released, so it stays off.
func (n *NetStack) forward(packet []byte) {
	view := buffer.NewViewWithData(packet)
	ip := header.IPv4(view.AsSlice())
	if !ip.IsValid(len(packet)) || ip.TTL() <= 1 {
		view.Release()
		return
	}
	ip.SetTTL(ip.TTL() - 1)
	ip.SetChecksum(0)
	ip.SetChecksum(^ip.CalculateChecksum())
	select {
	case n.incomingPacket <- view:
	case <-n.closed:
		view.Release()
	}
}
