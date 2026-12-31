package relay

import (
	"encoding/binary"
	"fmt"
	"net/netip"
)

// ProxyHeader builds a PROXY protocol header for a TCP connection.
func ProxyHeader(version int, src, dst netip.AddrPort) []byte {
	if version == 1 {
		return proxyV1Header(src, dst)
	}
	return ProxyV2Header(src, dst)
}

func proxyV1Header(src, dst netip.AddrPort) []byte {
	srcAddr, dstAddr := src.Addr().Unmap().WithZone(""), dst.Addr().Unmap().WithZone("")
	family := "TCP4"
	if !srcAddr.Is4() || !dstAddr.Is4() {
		family = "TCP6"
		srcAddr, dstAddr = netip.AddrFrom16(srcAddr.As16()), netip.AddrFrom16(dstAddr.As16())
	}
	return fmt.Appendf(nil, "PROXY %s %s %s %d %d\r\n", family, srcAddr, dstAddr, src.Port(), dst.Port())
}

var proxyV2Signature = []byte("\r\n\r\n\x00\r\nQUIT\n")

// ProxyV2Header builds a PROXY protocol v2 header for a TCP connection.
func ProxyV2Header(src, dst netip.AddrPort) []byte {
	srcAddr, dstAddr := src.Addr().Unmap(), dst.Addr().Unmap()
	header := append([]byte(nil), proxyV2Signature...)
	header = append(header, 0x21)
	var addrs []byte
	if srcAddr.Is4() && dstAddr.Is4() {
		header = append(header, 0x11)
		addrs = append(srcAddr.AsSlice(), dstAddr.AsSlice()...)
	} else {
		header = append(header, 0x21)
		s, d := srcAddr.As16(), dstAddr.As16()
		addrs = append(s[:], d[:]...)
	}
	addrs = binary.BigEndian.AppendUint16(addrs, src.Port())
	addrs = binary.BigEndian.AppendUint16(addrs, dst.Port())
	header = binary.BigEndian.AppendUint16(header, uint16(len(addrs)))
	return append(header, addrs...)
}
