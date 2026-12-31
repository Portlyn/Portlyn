package portforward

import (
	"encoding/binary"
	"encoding/hex"
	"strings"
	"testing"
)

func TestDefaultRoute(t *testing.T) {
	raw := make([]byte, 4)
	binary.NativeEndian.PutUint32(raw, binary.BigEndian.Uint32([]byte{172, 18, 0, 1}))
	table := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\n" +
		"eth0\t000012AC\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n" +
		"eth0\t00000000\t" + strings.ToUpper(hex.EncodeToString(raw)) + "\t0003\t0\t0\t0\t00000000\t0\t0\t0\n"
	if name, gateway := defaultRoute(strings.NewReader(table)); name != "eth0" || gateway.String() != "172.18.0.1" {
		t.Fatalf("got %s %s", name, gateway)
	}
	if name, gateway := defaultRoute(strings.NewReader("Iface\n")); name != "" || gateway.IsValid() {
		t.Fatalf("got %s %s", name, gateway)
	}
}
