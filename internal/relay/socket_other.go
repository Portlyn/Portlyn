//go:build !linux

package relay

import "net"

func newHostSocket(conn *net.UDPConn) PacketSocket {
	return NewSocket(conn)
}
