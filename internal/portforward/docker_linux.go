package portforward

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"io"
	"net/netip"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// ContainerGateway returns the Docker host as seen from inside of a container
// with a network of its own. It is not valid anywhere else.
func ContainerGateway() netip.Addr {
	if _, err := os.Stat("/.dockerenv"); err != nil {
		return netip.Addr{}
	}
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return netip.Addr{}
	}
	file, err := os.Open("/proc/net/route")
	if err != nil {
		return netip.Addr{}
	}
	defer file.Close()
	name, gateway := defaultRoute(file)
	if !gateway.IsValid() || driverOf(name) != "veth" {
		return netip.Addr{}
	}
	return gateway
}

func defaultRoute(table io.Reader) (string, netip.Addr) {
	lines := bufio.NewScanner(table)
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) < 8 || fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		raw, err := hex.DecodeString(fields[2])
		if err != nil || len(raw) != 4 {
			continue
		}
		var addr [4]byte
		binary.NativeEndian.PutUint32(addr[:], binary.BigEndian.Uint32(raw))
		if gateway := netip.AddrFrom4(addr); !gateway.IsUnspecified() {
			return fields[0], gateway
		}
	}
	return "", netip.Addr{}
}

// driverOf tells a container with a network of its own from one that uses the
// network of the host.
func driverOf(name string) string {
	socket, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return ""
	}
	defer func() { _ = unix.Close(socket) }()
	info, err := unix.IoctlGetEthtoolDrvinfo(socket, name)
	if err != nil {
		return ""
	}
	return unix.ByteSliceToString(info.Driver[:])
}
