// Package wake starts sleeping machines with a magic packet and finds out their
// hardware address.
package wake

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"time"
)

const (
	discardPort = 9
	arpTable    = "/proc/net/arp"
)

var ErrNoNetwork = errors.New("no network to send the packet to")

// Order asks a node for a packet, or for the address of a machine.
type Order struct {
	MAC  string `json:"mac,omitempty"`
	Host string `json:"host"`
}

// Answer says what the node did. SameNetwork is false when the machine is not
// next to the sender, a packet does not get to other networks.
type Answer struct {
	MAC         string `json:"mac,omitempty"`
	SameNetwork bool   `json:"same_network"`
}

// ParseMAC accepts all usual spellings and returns one with colons.
func ParseMAC(value string) (string, error) {
	mac, err := net.ParseMAC(strings.TrimSpace(value))
	if err != nil || len(mac) != 6 {
		return "", fmt.Errorf("%q is not a MAC address", value)
	}
	if mac[0]&1 != 0 || mac.String() == "00:00:00:00:00:00" {
		return "", fmt.Errorf("%q does not belong to a single machine", value)
	}
	return mac.String(), nil
}

func packet(mac net.HardwareAddr) []byte {
	out := make([]byte, 0, 102)
	for range 6 {
		out = append(out, 0xff)
	}
	for range 16 {
		out = append(out, mac...)
	}
	return out
}

type network struct {
	prefix    netip.Prefix
	broadcast netip.Addr
	mac       net.HardwareAddr
}

func networks() []network {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []network
	for _, item := range interfaces {
		if item.Flags&net.FlagUp == 0 || item.Flags&net.FlagBroadcast == 0 || item.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, err := item.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err != nil || !prefix.Addr().Is4() || prefix.Bits() > 30 {
				continue
			}
			out = append(out, network{prefix: prefix, broadcast: broadcastOf(prefix), mac: item.HardwareAddr})
		}
	}
	return out
}

func broadcastOf(prefix netip.Prefix) netip.Addr {
	bytes := prefix.Addr().As4()
	for bit := prefix.Bits(); bit < 32; bit++ {
		bytes[bit/8] |= 1 << (7 - bit%8)
	}
	return netip.AddrFrom4(bytes)
}

// Send puts the packet into every network this machine is in. The host only
// decides whether one of them is the right one.
func Send(ctx context.Context, order Order) (Answer, error) {
	spelled, err := ParseMAC(order.MAC)
	if err != nil {
		return Answer{}, err
	}
	mac, _ := net.ParseMAC(spelled)
	return send(mac, networks(), resolve(ctx, order.Host), discardPort)
}

func send(mac net.HardwareAddr, all []network, host netip.Addr, port uint16) (Answer, error) {
	answer, sent := Answer{MAC: mac.String()}, false
	failure := ErrNoNetwork
	for _, item := range all {
		conn, err := net.DialUDP("udp4", &net.UDPAddr{IP: item.prefix.Addr().AsSlice()}, net.UDPAddrFromAddrPort(netip.AddrPortFrom(item.broadcast, port)))
		if err == nil {
			_, err = conn.Write(packet(mac))
			_ = conn.Close()
		}
		if err != nil {
			failure = err
			continue
		}
		sent = true
		answer.SameNetwork = answer.SameNetwork || item.prefix.Contains(host)
	}
	if !sent {
		return Answer{}, failure
	}
	return answer, nil
}

// Find returns the hardware address of a host next to this machine.
func Find(ctx context.Context, host string) Answer {
	address := resolve(ctx, host)
	all := networks()
	if !address.IsValid() {
		return Answer{}
	}
	if address.IsLoopback() {
		return Answer{MAC: own(all), SameNetwork: true}
	}
	near := false
	for _, item := range all {
		if item.prefix.Addr() == address {
			return Answer{MAC: item.mac.String(), SameNetwork: true}
		}
		near = near || item.prefix.Contains(address)
	}
	if !near {
		return Answer{}
	}
	// Any packet makes the system look for the address first.
	if conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(address, discardPort))); err == nil {
		_, _ = conn.Write([]byte{0})
		_ = conn.Close()
	}
	for range 5 {
		if mac := lookup(address); mac != "" {
			return Answer{MAC: mac, SameNetwork: true}
		}
		select {
		case <-ctx.Done():
			return Answer{SameNetwork: true}
		case <-time.After(200 * time.Millisecond):
		}
	}
	return Answer{SameNetwork: true}
}

// own is the address of this machine. Made-up ones belong to containers and
// virtual machines, no packet wakes those.
func own(all []network) string {
	for _, item := range all {
		if len(item.mac) == 6 && item.mac[0]&2 == 0 {
			return item.mac.String()
		}
	}
	return ""
}

func lookup(address netip.Addr) string {
	table, err := os.Open(arpTable)
	if err != nil {
		return ""
	}
	defer table.Close()
	return readTable(table, address)
}

func readTable(table io.Reader, address netip.Addr) string {
	lines := bufio.NewScanner(table)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 4 || fields[0] != address.String() {
			continue
		}
		if mac, err := ParseMAC(fields[3]); err == nil {
			return mac
		}
	}
	return ""
}

func resolve(ctx context.Context, host string) netip.Addr {
	if address, err := netip.ParseAddr(host); err == nil {
		return address.Unmap()
	}
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
	if err != nil || len(addresses) == 0 {
		return netip.Addr{}
	}
	return addresses[0].Unmap()
}
