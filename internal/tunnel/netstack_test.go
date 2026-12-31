package tunnel

import (
	"bytes"
	"net"
	"net/netip"
	"testing"
	"time"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"
	"gvisor.dev/gvisor/pkg/tcpip/transport/tcp"
)

func TestNetStackHandsOutWaitingPacketsTogether(t *testing.T) {
	_, stack, err := CreateNetStack([]netip.Addr{netip.MustParseAddr("10.42.0.1")}, DefaultMTU)
	if err != nil {
		t.Fatal(err)
	}
	defer stack.Close()
	for size := range 3 {
		packet := make([]byte, header.IPv4MinimumSize+size)
		header.IPv4(packet).Encode(&header.IPv4Fields{
			TotalLength: uint16(len(packet)), TTL: 64, Protocol: 17,
			SrcAddr: tcpip.AddrFrom4([4]byte{10, 42, 0, 2}), DstAddr: tcpip.AddrFrom4([4]byte{10, 42, 0, 3}),
		})
		stack.forward(packet)
	}
	bufs, sizes := [][]byte{make([]byte, 100), make([]byte, 100), make([]byte, 100), make([]byte, 100)}, make([]int, 4)
	count, err := stack.Read(bufs, sizes, 16)
	if err != nil || count != 3 || sizes[0] != 20 || sizes[2] != 22 {
		t.Fatalf("read %d packets of %v bytes, %v", count, sizes, err)
	}
}

func TestNetStackLeavesRACKOff(t *testing.T) {
	_, stack, err := CreateNetStack([]netip.Addr{netip.MustParseAddr("10.42.0.1")}, DefaultMTU)
	if err != nil {
		t.Fatal(err)
	}
	defer stack.Close()
	var recovery tcpip.TCPRecovery
	if err := stack.Stack().TransportProtocolOption(tcp.ProtocolNumber, &recovery); err != nil || recovery != 0 {
		t.Fatalf("TCP recovery = %v, %v", recovery, err)
	}
}

func TestDatagramsFitThroughDSLite(t *testing.T) {
	hub, node := link{maxPacket: 1452}.connectOver(t, "udp")
	message := bytes.Repeat([]byte("portlyn!"), 400)
	buf := make([]byte, 4096)
	for _, pair := range [][2]net.Conn{{hub, node}, {node, hub}} {
		if _, err := pair[0].Write(message); err != nil {
			t.Fatal(err)
		}
		_ = pair[1].SetReadDeadline(time.Now().Add(3 * time.Second))
		if n, err := pair[1].Read(buf); err != nil || !bytes.Equal(buf[:n], message) {
			t.Fatalf("got %d of %d bytes, %v", n, len(message), err)
		}
	}
}

func TestSubnetProxyKeepsOneWayTraffic(t *testing.T) {
	for _, network := range []string{"tcp", "udp"} {
		t.Run(network, func(t *testing.T) {
			const idle = 300 * time.Millisecond
			device, tunnelSide := link{}.connectOver(t, network)
			lan, remote := net.Pipe()
			proxy := map[string]func(net.Conn, string, DialFunc, time.Duration){"tcp": proxyTCP, "udp": proxyUDP}[network]
			go proxy(tunnelSide, "", func(string, string) (net.Conn, error) { return remote, nil }, idle)
			buf := make([]byte, 8)
			for i := range 10 {
				if _, err := lan.Write([]byte("frame")); err != nil {
					t.Fatalf("write %d: %v", i, err)
				}
				_ = device.SetReadDeadline(time.Now().Add(5 * time.Second))
				if n, err := device.Read(buf); err != nil || string(buf[:n]) != "frame" {
					t.Fatalf("stream cut after %d frames: %q, %v", i, buf[:n], err)
				}
				time.Sleep(idle / 4)
			}
		})
	}
}
