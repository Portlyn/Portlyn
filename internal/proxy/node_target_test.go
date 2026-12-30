package proxy

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

type fakeNodeTunnel map[string]string

func (f fakeNodeTunnel) Started() bool { return true }

func (f fakeNodeTunnel) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	target, ok := f[address]
	if !ok {
		return nil, fmt.Errorf("node does not listen on %s", address)
	}
	return (&net.Dialer{}).DialContext(ctx, network, target)
}

func TestServicesOnTheSameNodePortStayApart(t *testing.T) {
	node := uint(7)
	tunnel := fakeNodeTunnel{}
	routes := make([]routing.RouteConfig, 0, 2)
	for id, name := range map[uint]string{1: "public", 2: "admin"} {
		app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, "%s host=%s", name, r.Host)
		}))
		defer app.Close()
		tunnel[fmt.Sprintf("10.42.0.3:%d", domain.ServiceTunnelPort(id))] = strings.TrimPrefix(app.URL, "http://")
		routes = append(routes, routing.RouteConfig{
			ServiceID:       id,
			ServiceName:     name,
			Host:            name + ".example.com",
			Path:            "/",
			TargetURL:       fmt.Sprintf("http://192.168.1.1%d:8080", id),
			EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic},
			Service:         domain.Service{ID: id, NodeID: &node, Node: &domain.Node{ID: node, WGTunnelIP: "10.42.0.3"}},
		})
	}
	manager := NewManager(newFakeRoutingStore(routes...), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{TunnelDialer: tunnel})

	for _, name := range []string{"public", "admin"} {
		req := httptest.NewRequest(http.MethodGet, "http://"+name+".example.com/", nil)
		rec := httptest.NewRecorder()
		manager.Handler().ServeHTTP(rec, req)
		if want := name + " host=10.42.0.3:8080"; rec.Body.String() != want {
			t.Errorf("%s.example.com answered %d %q, want %q", name, rec.Code, rec.Body.String(), want)
		}
	}
}
