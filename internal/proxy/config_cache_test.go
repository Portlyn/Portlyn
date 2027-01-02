package proxy

import (
	"fmt"
	"testing"
	"time"
)

func TestMadeUpHostsDoNotFillTheMemory(t *testing.T) {
	cache := NewInMemoryConfigCache()
	for i := range 3 * maxCachedHosts {
		if err := cache.SetRoutesForHost(t.Context(), fmt.Sprintf("%d.example.com", i), nil, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	if len(cache.items) > maxCachedHosts {
		t.Fatalf("%d hosts are remembered", len(cache.items))
	}
}
