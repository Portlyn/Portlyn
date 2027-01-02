package tunnel

import (
	"fmt"
	"net/netip"
	"testing"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
)

func TestAPeerThatNeverConnectedIsNotLogged(t *testing.T) {
	stack, _, err := CreateNetStack([]netip.Addr{netip.MustParseAddr("10.42.0.1")}, 1280)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	logger := &device.Logger{Verbosef: device.DiscardLogf, Errorf: withoutAbsentPeers(func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	})}
	dev := device.NewDevice(stack, conn.NewDefaultBind(), logger)
	defer dev.Close()
	peer, err := dev.NewPeer(device.NoisePublicKey{9})
	if err != nil {
		t.Fatal(err)
	}
	if err := peer.SendHandshakeInitiation(false); err == nil {
		t.Fatal("sent to a peer without an address")
	}
	logger.Errorf("listening failed: %d", 7)
	if len(lines) != 1 || lines[0] != "listening failed: 7" {
		t.Error(lines)
	}
}
