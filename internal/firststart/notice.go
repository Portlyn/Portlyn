package firststart

import (
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
)

// PrintLink writes the link of the setup page to the log.
func PrintLink(out io.Writer, listen, code string) {
	printLink(out, ownHost(), listen, code)
}

func printLink(out io.Writer, host, listen, code string) {
	fmt.Fprintf(out, "\n  Portlyn has no account yet. Open this link to set it up:\n\n  %s/setup?code=%s\n\n", HTTPAddress(host, listen), code)
	if addr, err := netip.ParseAddr(host); err != nil || addr.IsPrivate() || addr.IsLoopback() {
		fmt.Fprintf(out, "  If it does not open, put the address of your server in place of %s.\n\n", host)
	}
}

// HTTPAddress is where a browser finds a host that listens without HTTPS.
func HTTPAddress(host, listen string) string {
	if _, port, err := net.SplitHostPort(listen); err == nil && port != "80" {
		return "http://" + net.JoinHostPort(host, port)
	}
	if addr, err := netip.ParseAddr(host); err == nil && addr.Is6() {
		host = "[" + host + "]"
	}
	return "http://" + host
}

// ownHost is the address that other machines most likely reach this one with. In
// a container nobody outside knows it.
func ownHost() string {
	for _, marker := range []string{"/.dockerenv", "/run/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return "localhost"
		}
	}
	// Asks the routing table, nothing is sent.
	for _, target := range []string{"192.0.2.1:9", "[2001:db8::1]:9"} {
		if conn, err := net.Dial("udp", target); err == nil {
			defer conn.Close()
			if local, ok := conn.LocalAddr().(*net.UDPAddr); ok {
				return local.IP.String()
			}
		}
	}
	return "localhost"
}
