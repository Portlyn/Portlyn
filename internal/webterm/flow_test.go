package webterm

import (
	"context"
	"testing"
	"time"
)

func TestOutputWaitsForThePage(t *testing.T) {
	f := newFlow()
	f.sent(context.Background(), flowWindow)
	passed := make(chan struct{})
	go func() {
		f.sent(context.Background(), 1000)
		close(passed)
	}()
	select {
	case <-passed:
		t.Fatal("more was sent than the page can show")
	case <-time.After(50 * time.Millisecond):
	}
	f.acknowledge(1000)
	select {
	case <-passed:
	case <-time.After(time.Second):
		t.Fatal("the output does not go on")
	}
}
