package http

import (
	"os"
	"testing"
	"time"
)

// Most targets in the tests do not exist. Those that do are on this machine.
func TestMain(m *testing.M) {
	targetTimeout = 300 * time.Millisecond
	os.Exit(m.Run())
}
