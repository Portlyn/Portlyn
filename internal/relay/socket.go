package relay

import (
	"net"
	"net/netip"
)

type plainSocket struct {
	net.PacketConn
}

func NewSocket(conn net.PacketConn) PacketSocket {
	return plainSocket{conn}
}

func (s plainSocket) ReadPacket(buf []byte) (int, Packet, error) {
	n, from, err := s.ReadFrom(buf)
	if err != nil {
		return 0, Packet{}, err
	}
	udp, ok := from.(*net.UDPAddr)
	if !ok {
		return 0, Packet{}, net.UnknownNetworkError(from.Network())
	}
	return n, Packet{Source: unmap(udp.AddrPort())}, nil
}

func (s plainSocket) WritePacket(buf []byte, to Packet) error {
	_, err := s.WriteTo(buf, net.UDPAddrFromAddrPort(to.Source))
	return err
}

func ListenUDP(address string) (PacketSocket, error) {
	conn, err := net.ListenPacket("udp", address)
	if err != nil {
		return nil, err
	}
	return newHostSocket(conn.(*net.UDPConn)), nil
}

func unmap(ap netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port())
}
