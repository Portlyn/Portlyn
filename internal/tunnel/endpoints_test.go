package tunnel

import (
	"fmt"
	"testing"
	"time"
)

func TestEndpointsOfConnectedPeers(t *testing.T) {
	now := time.Now()
	hexKey := func(digit string) string {
		out := ""
		for range 64 {
			out += digit
		}
		return out
	}
	state := fmt.Sprintf(`private_key=%s
listen_port=51820
public_key=%s
endpoint=203.0.113.7:51820
last_handshake_time_sec=%d
last_handshake_time_nsec=0
public_key=%s
endpoint=[2001:db8::1]:4711
last_handshake_time_sec=%d
public_key=%s
last_handshake_time_sec=0
`, hexKey("0"), hexKey("1"), now.Unix()-20, hexKey("2"), now.Add(-time.Hour).Unix(), hexKey("3"))
	connected, _ := hexToKey(hexKey("1"))
	got := connectedEndpoints(state, now)
	if len(got) != 1 || got[connected].String() != "203.0.113.7" {
		t.Fatalf("got %v", got)
	}
}
