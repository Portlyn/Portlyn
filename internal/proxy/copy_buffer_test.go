package proxy

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

func TestAnswersShareTheirBuffers(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer app.Close()
	manager := NewManager(newFakeRoutingStore(routing.RouteConfig{
		ServiceID: 1, Host: "app.example.com", Path: "/", TargetURL: app.URL,
		EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic}, Service: domain.Service{ID: 1},
	}), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{})
	handler := manager.Handler()
	const requests = 400
	ask := func() {
		for range requests {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "http://app.example.com/", nil))
			if rec.Body.String() != "ok" {
				t.Fatal(rec.Code, rec.Body.String())
			}
		}
	}
	ask()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	ask()
	runtime.ReadMemStats(&after)
	if each := (after.TotalAlloc - before.TotalAlloc) / requests; each > 36<<10 {
		t.Errorf("%d bytes for each request", each)
	} else {
		t.Logf("%d bytes for each request", each)
	}
}
