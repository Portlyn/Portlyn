package relay

import (
	"net"
	"net/netip"

	"golang.org/x/sys/unix"
)

// golang.org/x/net/ipv6 drops IPv4-mapped source addresses, so the packet info
// is set by hand to answer IPv4 clients on a dual-stack socket.
type hostSocket struct {
	*net.UDPConn
	v4Only bool
}

func newHostSocket(conn *net.UDPConn) PacketSocket {
	raw, err := conn.SyscallConn()
	if err != nil {
		return NewSocket(conn)
	}
	var v4Only bool
	var optErr error
	err = raw.Control(func(fd uintptr) {
		var family int
		if family, optErr = unix.GetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_DOMAIN); optErr != nil {
			return
		}
		if v4Only = family == unix.AF_INET; v4Only {
			optErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_PKTINFO, 1)
			return
		}
		optErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_RECVPKTINFO, 1)
	})
	if err != nil || optErr != nil {
		return NewSocket(conn)
	}
	return hostSocket{conn, v4Only}
}

func (s hostSocket) ReadPacket(buf []byte) (int, Packet, error) {
	oob := make([]byte, 64)
	n, oobn, _, from, err := s.ReadMsgUDPAddrPort(buf, oob)
	if err != nil {
		return 0, Packet{}, err
	}
	return n, Packet{Source: unmap(from), Local: localAddr(oob[:oobn])}, nil
}

func localAddr(oob []byte) netip.Addr {
	messages, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return netip.Addr{}
	}
	for _, message := range messages {
		switch {
		case message.Header.Level == unix.IPPROTO_IPV6 && message.Header.Type == unix.IPV6_PKTINFO && len(message.Data) >= unix.SizeofInet6Pktinfo:
			return netip.AddrFrom16([16]byte(message.Data[:16])).Unmap()
		case message.Header.Level == unix.IPPROTO_IP && message.Header.Type == unix.IP_PKTINFO && len(message.Data) >= unix.SizeofInet4Pktinfo:
			return netip.AddrFrom4([4]byte(message.Data[8:12]))
		}
	}
	return netip.Addr{}
}

func (s hostSocket) WritePacket(buf []byte, to Packet) error {
	var oob []byte
	switch {
	case !to.Local.IsValid():
	case s.v4Only:
		oob = unix.PktInfo4(&unix.Inet4Pktinfo{Spec_dst: to.Local.As4()})
	default:
		oob = unix.PktInfo6(&unix.Inet6Pktinfo{Addr: to.Local.As16()})
	}
	_, _, err := s.WriteMsgUDPAddrPort(buf, oob, to.Source)
	return err
}
