package tunnel

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"gvisor.dev/gvisor/pkg/tcpip/header"
)

// Flow is what a packet says about where it comes from and where it goes.
type Flow struct {
	Src, Dst netip.Addr
	// HasPorts is false for everything but TCP and UDP, and for the later
	// fragments of a packet, which carry no ports.
	HasPorts         bool
	SrcPort, DstPort uint16
	// Opens is true for a packet that asks for a new TCP connection, or could.
	Opens bool
}

func flowOf(packet []byte) (Flow, bool) {
	if len(packet) < header.IPv4MinimumSize {
		return Flow{}, false
	}
	ip := header.IPv4(packet)
	flow := Flow{Src: netip.AddrFrom4(ip.SourceAddress().As4()), Dst: netip.AddrFrom4(ip.DestinationAddress().As4())}
	start := int(ip.HeaderLength())
	proto := ip.TransportProtocol()
	flow.Opens = proto == header.TCPProtocolNumber && opensTCP(packet, start, int(ip.FragmentOffset()))
	if (proto != header.TCPProtocolNumber && proto != header.UDPProtocolNumber) || ip.FragmentOffset() != 0 || start < header.IPv4MinimumSize || len(packet) < start+4 {
		return flow, true
	}
	ports := header.UDP(packet[start:])
	flow.HasPorts, flow.SrcPort, flow.DstPort = true, ports.SourcePort(), ports.DestinationPort()
	return flow, true
}

// opensTCP also holds for fragments that hide the flags or could replace them.
func opensTCP(packet []byte, start, offset int) bool {
	if offset != 0 {
		return offset < header.TCPMinimumSize
	}
	if start < header.IPv4MinimumSize || len(packet) < start+header.TCPMinimumSize {
		return true
	}
	flags := header.TCP(packet[start:]).Flags()
	return flags.Contains(header.TCPFlagSyn) && !flags.Contains(header.TCPFlagAck)
}

type PortRange struct{ First, Last uint16 }

const maxPortRanges = 32

// ParsePorts reads a list like "443, 8000-8100". Nothing means all ports.
func ParsePorts(value string) ([]PortRange, error) {
	parts := splitCSV(value)
	if len(parts) > maxPortRanges {
		return nil, &SettingError{"device_ports_invalid", fmt.Sprintf("at most %d ports or ranges", maxPortRanges)}
	}
	ranges := make([]PortRange, 0, len(parts))
	for _, part := range parts {
		from, to, isRange := strings.Cut(part, "-")
		if !isRange {
			to = from
		}
		first, firstErr := strconv.ParseUint(strings.TrimSpace(from), 10, 16)
		last, lastErr := strconv.ParseUint(strings.TrimSpace(to), 10, 16)
		if firstErr != nil || lastErr != nil || first == 0 || last < first {
			return nil, &SettingError{"device_ports_invalid", fmt.Sprintf("%q is not a port like 443 or a range like 8000-8100", part)}
		}
		ranges = append(ranges, PortRange{uint16(first), uint16(last)})
	}
	return ranges, nil
}

func formatPorts(ranges []PortRange) string {
	parts := make([]string, 0, len(ranges))
	for _, ports := range ranges {
		text := strconv.Itoa(int(ports.First))
		if ports.Last != ports.First {
			text += "-" + strconv.Itoa(int(ports.Last))
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, ",")
}

// ForwardRule lets packets pass between peers. Ports limit the side that is
// asked, which is the source when Reply is set. A reply opens no connection, so
// that a node cannot reach into the devices that use it.
type ForwardRule struct {
	Sources      []netip.Prefix
	Destinations []netip.Prefix
	Ports        []PortRange
	Reply        bool
}

func (rule ForwardRule) allows(flow Flow) bool {
	if !prefixesContain(rule.Sources, flow.Src) || !prefixesContain(rule.Destinations, flow.Dst) {
		return false
	}
	if rule.Reply && flow.Opens {
		return false
	}
	if len(rule.Ports) == 0 {
		return true
	}
	port := flow.DstPort
	if rule.Reply {
		port = flow.SrcPort
	}
	return flow.HasPorts && slices.ContainsFunc(rule.Ports, func(ports PortRange) bool {
		return port >= ports.First && port <= ports.Last
	})
}
