package proxy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

type silentTunnel struct{}

func (silentTunnel) Started() bool { return true }

func (silentTunnel) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	patience := time.NewTimer(time.Minute)
	defer patience.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-patience.C:
		return nil, &net.OpError{Op: "connect", Err: &net.DNSError{Err: "operation timed out"}}
	}
}

func TestASilentNodeIsAnsweredSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id, seen := uint(7), time.Now()
		node := domain.Node{ID: id, LastSeenAt: &seen, WGTunnelIP: "10.42.0.7"}
		route := routing.RouteConfig{
			ServiceID: 1, Host: "app.example.com", Path: "/", TargetURL: "http://10.42.0.7:8080",
			EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic},
			Service:         domain.Service{ID: 1, NodeID: &id, Node: &node},
		}
		manager := NewManager(newFakeRoutingStore(route), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{TunnelDialer: silentTunnel{}})
		handler := manager.Handler()
		for try := range 4 {
			started := time.Now()
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://app.example.com/", nil))
			waited := time.Since(started)
			if rec.Code != http.StatusBadGateway && rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("try %d: %d", try, rec.Code)
			}
			if waited > 10*time.Second || (try == 3 && waited > 0) {
				t.Errorf("try %d waited %s", try, waited)
			}
		}
	})
}
