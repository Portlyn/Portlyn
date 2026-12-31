package tunnel

import (
	"fmt"
	"strings"

	"golang.zx2c4.com/wireguard/device"
)

// serverLogger leaves out peers that never connected. The hub cannot call them
// and would say so every five seconds.
func serverLogger(level int) *device.Logger {
	logger := device.NewLogger(level, "portlyn-wg: ")
	logger.Errorf = withoutAbsentPeers(logger.Errorf)
	return logger
}

func withoutAbsentPeers(write func(string, ...any)) func(string, ...any) {
	return func(format string, args ...any) {
		if text := fmt.Sprintf(format, args...); !strings.HasSuffix(text, "no known endpoint for peer") {
			write("%s", text)
		}
	}
}
