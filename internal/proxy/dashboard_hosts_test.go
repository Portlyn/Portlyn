package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDashboardHostsCanChange(t *testing.T) {
	manager := NewManager(newFakeRoutingStore(), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{
		AdminHost:       "portlyn.example.com",
		EmbeddedAdminUI: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) }),
	})
	served := func(host string) bool {
		request := httptest.NewRequest(http.MethodGet, "http://"+host+"/", nil)
		request.RemoteAddr = "198.51.100.7:4000"
		answer := httptest.NewRecorder()
		manager.Handler().ServeHTTP(answer, request)
		return answer.Code == http.StatusTeapot
	}
	if !served("portlyn.example.com") || served("203.0.113.9") {
		t.Fatal("wrong hosts at the start")
	}
	manager.SetDashboardHosts("", "new.example.com", "203.0.113.9", "2001:db8::1")
	for host, want := range map[string]bool{"new.example.com": true, "203.0.113.9": true, "203.0.113.9:8080": true, "[2001:db8::1]": true, "portlyn.example.com": false, "other.example.com": false} {
		if served(host) != want {
			t.Errorf("%s: served %v", host, !want)
		}
	}
	manager.SetDashboardHosts("new.example.com")
	if served("203.0.113.9") {
		t.Error("the temporary host stays open")
	}
}
