package dockerscan

import (
	"context"
	"errors"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestWatchReportsChangesAndTriesAgain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	opened := 0
	open := func() (*Scanner, error) {
		opened++
		switch {
		case opened < 3:
			return nil, nil
		case opened < 8:
			return nil, errors.New("first")
		default:
			return nil, errors.New("second")
		}
	}
	var got []string
	watch(ctx, time.Millisecond, time.Hour, open, func(report domain.ContainerReport) bool {
		got = append(got, report.Error)
		if len(got) == 3 {
			cancel()
		}
		return len(got) > 1
	})
	if len(got) != 3 || got[0] != "first" || got[1] != "first" || got[2] != "second" {
		t.Fatalf("got %v", got)
	}
}

func TestDiscoveryCanBeTurnedOff(t *testing.T) {
	t.Setenv(EnvHost, "off")
	if scanner, err := Open(); scanner != nil || err != nil {
		t.Fatalf("got %v, %v", scanner, err)
	}
}
