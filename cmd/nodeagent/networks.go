package main

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Interfaces of containers, virtual machines and other tunnels.
var virtualInterface = regexp.MustCompile(`^(docker|br-[0-9a-f]{12}$|veth|virbr|vmnet|vboxnet|vEthernet|bridge1\d\d$|cni|cali|cilium|kube|flannel|podman|lxcbr|lxdbr|incusbr|tun|tap|utun|wg|tailscale|zt|nebula)`)

func platform() string {
	if inContainer() {
		return "docker"
	}
	return runtime.GOOS
}

func inContainer() bool {
	return slices.ContainsFunc([]string{"/.dockerenv", "/run/.containerenv"}, func(marker string) bool {
		_, err := os.Stat(marker)
		return err == nil
	})
}

// localNetworks lists the private networks this machine is connected to.
func localNetworks() []string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	container := inContainer()
	var out []string
	for _, item := range interfaces {
		if item.Flags&net.FlagUp == 0 || item.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 || virtualInterface.MatchString(item.Name) {
			continue
		}
		if container && isContainerLink("/sys/class/net", item.Name) {
			continue
		}
		addresses, err := item.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			if network, ok := privateNetwork(address.String()); ok && !slices.Contains(out, network) {
				out = append(out, network)
			}
		}
	}
	slices.Sort(out)
	return out
}

// isContainerLink recognizes the network that only exists between container
// and host. With host networking the real interfaces show up instead.
func isContainerLink(sys, name string) bool {
	own, err := os.ReadFile(filepath.Join(sys, name, "ifindex"))
	if err != nil {
		return false
	}
	peer, err := os.ReadFile(filepath.Join(sys, name, "iflink"))
	return err == nil && strings.TrimSpace(string(own)) != strings.TrimSpace(string(peer))
}

func privateNetwork(address string) (string, bool) {
	prefix, err := netip.ParsePrefix(address)
	if err != nil || !prefix.Addr().Is4() || !prefix.Addr().IsPrivate() || prefix.Bits() < 8 || prefix.Bits() > 30 {
		return "", false
	}
	return prefix.Masked().String(), true
}
