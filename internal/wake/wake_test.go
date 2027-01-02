package wake

import (
	"bytes"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestParseMAC(t *testing.T) {
	for in, want := range map[string]string{
		"00-11-22-AA-BB-CC":       "00:11:22:aa:bb:cc",
		" 0011.22aa.bbcc ":        "00:11:22:aa:bb:cc",
		"ff:ff:ff:ff:ff:ff":       "",
		"00:00:00:00:00:00":       "",
		"01:00:5e:00:00:01":       "",
		"02:00:5e:10:00:00:00:01": "",
		"nas":                     "",
	} {
		if got, err := ParseMAC(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
}

func TestThePacketReachesTheNetwork(t *testing.T) {
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	loopback := netip.MustParseAddr("127.0.0.1")
	near := network{prefix: netip.MustParsePrefix("127.0.0.1/8"), broadcast: loopback}
	mac := net.HardwareAddr{0, 0x11, 0x22, 0x33, 0x44, 0x55}
	port := receiver.LocalAddr().(*net.UDPAddr).AddrPort().Port()

	answer, err := send(mac, []network{near}, loopback, port)
	if err != nil || !answer.SameNetwork {
		t.Fatalf("%+v %v", answer, err)
	}
	_ = receiver.SetReadDeadline(time.Now().Add(5 * time.Second))
	got := make([]byte, 200)
	count, err := receiver.Read(got)
	if err != nil {
		t.Fatal(err)
	}
	want := append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(mac, 16)...)
	if !bytes.Equal(got[:count], want) {
		t.Fatalf("% x", got[:count])
	}

	if answer, err := send(mac, []network{near}, netip.MustParseAddr("192.168.1.20"), port); err != nil || answer.SameNetwork {
		t.Fatalf("a machine elsewhere counts as next to this one: %+v %v", answer, err)
	}
	if _, err := send(mac, nil, loopback, port); err == nil {
		t.Fatal("nothing was sent and nobody was told")
	}
}

func TestBroadcast(t *testing.T) {
	for prefix, want := range map[string]string{"192.168.1.20/24": "192.168.1.255", "10.1.2.3/20": "10.1.15.255", "172.16.4.9/30": "172.16.4.11"} {
		if got := broadcastOf(netip.MustParsePrefix(prefix)); got.String() != want {
			t.Errorf("%s: %s", prefix, got)
		}
	}
}

func TestReadTable(t *testing.T) {
	const table = `IP address       HW type     Flags       HW address            Mask     Device
192.168.1.20     0x1         0x2         00:11:32:AA:bb:cc     *        eth0
192.168.1.21     0x1         0x0         00:00:00:00:00:00     *        eth0
`
	for address, want := range map[string]string{"192.168.1.20": "00:11:32:aa:bb:cc", "192.168.1.21": "", "192.168.1.2": ""} {
		if got := readTable(strings.NewReader(table), netip.MustParseAddr(address)); got != want {
			t.Errorf("%s: %q", address, got)
		}
	}
}
