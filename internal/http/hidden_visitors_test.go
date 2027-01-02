package http

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

// The dashboard cannot read null in place of a list.
func TestTheOverviewOfAHubWithoutWarningsHasLists(t *testing.T) {
	api := newRulesServer(t)
	api.server.proxy = proxy.NewManager(store.NewRoutingStore(api.server.db), nil, nil, nil, nil, nil, nil, proxy.ManagerOptions{})
	settings, err := api.server.appSettings.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings.OTPEnabled, settings.RequireMFAForAdmins = false, false
	if err := api.server.appSettings.Upsert(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	var overview struct{ Warnings, Health map[string]any }
	if status := api.call(http.MethodGet, "/system/overview", "", &overview); status != http.StatusOK {
		t.Fatal(status)
	}
	for name, list := range overview.Warnings {
		if list == nil {
			t.Errorf("warnings.%s is null", name)
		}
	}
	for name, list := range overview.Health {
		if list == nil {
			t.Errorf("health.%s is null", name)
		}
	}
}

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
