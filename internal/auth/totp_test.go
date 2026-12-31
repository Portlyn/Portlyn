package auth

import (
	"testing"
	"time"
)

func TestCodesOfClocksThatDiffer(t *testing.T) {
	const secret = "JBSWY3DPEHPK3PXP"
	now := time.Date(2026, 12, 31, 12, 0, 1, 0, time.UTC)
	for off, want := range map[time.Duration]bool{0: true, -30 * time.Second: true, 30 * time.Second: true, -time.Minute: false, time.Minute: false} {
		counter, ok := validateTOTP(secret, generateTOTP(secret, now.Add(off)), now)
		if ok != want || (ok && counter != uint64(now.Add(off).Unix()/30)) {
			t.Errorf("clock off by %s: %v %d", off, ok, counter)
		}
	}
}
