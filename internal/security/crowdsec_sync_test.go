package security

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCrowdSecAsksForTheFullListUntilItHasIt(t *testing.T) {
	var full atomic.Int32
	var ready atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/decisions/stream" {
			return
		}
		if !ready.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Query().Get("startup") != "true" {
			_, _ = io.WriteString(w, `{"new":null,"deleted":null}`)
			return
		}
		full.Add(1)
		_, _ = io.WriteString(w, `{"new":[{"scope":"Ip","value":"203.0.113.9","type":"ban","scenario":"ssh"}],"deleted":null}`)
	}))
	defer api.Close()

	c := NewCrowdSec()
	c.httpClient = api.Client()
	c.Configure(api.URL, "key", 20*time.Millisecond)
	c.Start(context.Background())
	eventually(t, func() bool { _, problem := c.LastSync(); return problem == "the bouncer key is not accepted" })

	ready.Store(true)
	blocked := func() bool { hit, _ := c.IsBlocked(net.ParseIP("203.0.113.9")); return hit }
	eventually(t, blocked)
	if at, problem := c.LastSync(); at.IsZero() || problem != "" {
		t.Fatalf("last sync %s, problem %q", at, problem)
	}
	time.Sleep(80 * time.Millisecond)
	if full.Load() != 1 {
		t.Fatalf("the full list was asked for %d times", full.Load())
	}

	c.Disable()
	if c.Enabled() || blocked() {
		t.Fatal("still blocking after it was turned off")
	}
}

func eventually(t *testing.T, reached func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !reached() {
		if time.Now().After(deadline) {
			t.Fatal("not reached in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
