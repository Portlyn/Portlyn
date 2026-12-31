package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrivateNetwork(t *testing.T) {
	for address, want := range map[string]string{
		"192.168.1.7/24": "192.168.1.0/24", "10.1.2.3/16": "10.1.0.0/16", "172.20.0.5/22": "172.20.0.0/22",
		"203.0.113.9/24": "", "192.168.1.7/32": "", "fd00::1/64": "", "169.254.3.4/16": "", "127.0.0.1/8": "",
	} {
		if got, ok := privateNetwork(address); got != want || ok != (want != "") {
			t.Errorf("%s: %q", address, got)
		}
	}
}

func TestVirtualInterfaces(t *testing.T) {
	for name, want := range map[string]bool{
		"docker0": true, "br-1a2b3c4d5e6f": true, "veth12": true, "virbr0": true, "tailscale0": true, "utun3": true, "bridge100": true, "vEthernet (WSL)": true,
		"eth0": false, "enp3s0": false, "br-lan": false, "br0": false, "vmbr0": false, "bond0": false, "ovs_eth0": false, "wlan0": false, "en0": false, "Ethernet": false,
	} {
		if virtualInterface.MatchString(name) != want {
			t.Errorf("%s: want %v", name, want)
		}
	}
}

func TestContainerLink(t *testing.T) {
	sys := t.TempDir()
	write := func(name, ifindex, iflink string) {
		dir := filepath.Join(sys, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, "ifindex"), []byte(ifindex+"\n"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, "iflink"), []byte(iflink+"\n"), 0o600)
	}
	write("eth0", "2", "41")
	write("enp3s0", "2", "2")
	if !isContainerLink(sys, "eth0") || isContainerLink(sys, "enp3s0") || isContainerLink(sys, "missing") {
		t.Fatal("the network between container and host was not told apart")
	}
}
