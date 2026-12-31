package main

import (
	"net/netip"
	"unsafe"

	"golang.org/x/sys/unix"
)

const hopTimeoutMillis = 1000

// firstHops names the routers on the way to the target. It sends packets that
// expire on the way and reads who reports that, which needs no privileges.
func firstHops(target netip.AddrPort, count int) []netip.Addr {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil
	}
	defer unix.Close(fd)
	if unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_RECVERR, 1) != nil ||
		unix.Connect(fd, &unix.SockaddrInet4{Port: int(target.Port()), Addr: target.Addr().As4()}) != nil {
		return nil
	}
	var hops []netip.Addr
	for ttl := 1; ttl <= count; ttl++ {
		if unix.SetsockoptInt(fd, unix.SOL_IP, unix.IP_TTL, ttl) != nil {
			return hops
		}
		if _, err := unix.Write(fd, []byte{0}); err != nil {
			continue
		}
		waiting := []unix.PollFd{{Fd: int32(fd)}}
		if ready, err := unix.Poll(waiting, hopTimeoutMillis); err != nil || ready == 0 {
			continue
		}
		control := make([]byte, 512)
		_, size, _, _, err := unix.Recvmsg(fd, make([]byte, 64), control, unix.MSG_ERRQUEUE)
		if err != nil {
			continue
		}
		if hop, ok := reportedBy(control[:size]); ok {
			hops = append(hops, hop)
		}
	}
	return hops
}

// reportedBy reads the sender of an ICMP message. The kernel puts its address
// behind the error.
func reportedBy(control []byte) (netip.Addr, bool) {
	messages, err := unix.ParseSocketControlMessage(control)
	if err != nil {
		return netip.Addr{}, false
	}
	const errorSize = int(unsafe.Sizeof(unix.SockExtendedErr{}))
	for _, message := range messages {
		if message.Header.Level != unix.SOL_IP || message.Header.Type != unix.IP_RECVERR || len(message.Data) < errorSize+8 {
			continue
		}
		return netip.AddrFrom4([4]byte(message.Data[errorSize+4 : errorSize+8])), true
	}
	return netip.Addr{}, false
}
