package http

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

func TestTheOverviewNamesWhatHidesVisitors(t *testing.T) {
	api := newRulesServer(t)
	api.server.proxy = proxy.NewManager(store.NewRoutingStore(api.server.db), nil, nil, nil, nil, nil, nil, proxy.ManagerOptions{ContainerGateway: netip.MustParseAddr("172.17.0.1")})
	for range 20 {
		r := httptest.NewRequest(http.MethodGet, "http://photos.example.com/", nil)
		r.RemoteAddr = "172.17.0.1:4000"
		api.server.proxy.Handler().ServeHTTP(httptest.NewRecorder(), r)
	}
	var overview struct {
		Warnings struct {
			Config []struct{ Code, Address string }
		}
	}
	if status := api.call(http.MethodGet, "/system/overview", "", &overview); status != http.StatusOK {
		t.Fatal(status)
	}
	for _, item := range overview.Warnings.Config {
		if item.Code == "visitors_hidden_by_container" && item.Address == "172.17.0.1" {
			return
		}
	}
	t.Fatalf("%+v", overview.Warnings.Config)
}
