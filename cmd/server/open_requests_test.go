package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAnOpenStreamDoesNotHoldUpTheEnd(t *testing.T) {
	stop, end := context.WithCancel(context.Background())
	defer end()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}))
	server.Config.BaseContext = requestsUntil(stop, 100*time.Millisecond)
	server.Start()
	defer server.Close()
	stream, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()

	end()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Config.Shutdown(ctx); err != nil {
		t.Fatalf("the stream is still open: %v", err)
	}
}
