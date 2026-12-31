package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

func TestTheHubNeverAnswersForANodeThatHasNotConnected(t *testing.T) {
	onTheHub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hub")) }))
	defer onTheHub.Close()
	id, seen := uint(7), time.Now()
	for name, tc := range map[string]struct {
		node   domain.Node
		skip   bool
		status int
	}{
		"prepared":                {node: domain.Node{ID: id}, status: http.StatusBadGateway},
		"prepared, own transport": {node: domain.Node{ID: id}, skip: true, status: http.StatusBadGateway},
		"without a tunnel":        {node: domain.Node{ID: id, LastSeenAt: &seen}, status: http.StatusOK},
	} {
		route := routing.RouteConfig{
			ServiceID: 1, Host: "app.example.com", Path: "/", TargetURL: onTheHub.URL,
			EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic},
			Service:         domain.Service{ID: 1, NodeID: &id, Node: &tc.node, UpstreamSkipVerify: tc.skip},
		}
		manager := NewManager(newFakeRoutingStore(route), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{TunnelDialer: fakeNodeTunnel{}})
		rec := httptest.NewRecorder()
		manager.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://app.example.com/", nil))
		if rec.Code != tc.status {
			t.Errorf("%s: %d %q, want %d", name, rec.Code, rec.Body.String(), tc.status)
		}
	}
}
