package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gorm.io/gorm"
)

func TestNobodyIsSentToSignInWhileTheDatabaseIsAway(t *testing.T) {
	g := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	_, landing := g.signIn(t, "a@example.com", "wiki.other.test", "/")
	cookie := hostCookie(t, landing)
	html := http.Header{"Accept": {"text/html"}}
	if rec := g.serve(http.MethodGet, wiki+"/", html, cookie); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	away := false
	if err := g.db.Callback().Query().Before("gorm:query").Register("away", func(tx *gorm.DB) {
		if away {
			_ = tx.AddError(&net.OpError{Op: "dial", Err: errors.New("connection refused")})
		}
	}); err != nil {
		t.Fatal(err)
	}
	away = true
	g.auth.InvalidateAll()
	for name, header := range map[string]http.Header{"page": html, "app": nil} {
		if rec := g.serve(http.MethodGet, wiki+"/", header, cookie); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Header().Get("Location"))
		}
	}
	away = false
	if rec := g.serve(http.MethodGet, wiki+"/", html, cookie); rec.Code != http.StatusOK {
		t.Errorf("afterwards: %d", rec.Code)
	}
}

type awayRoutes struct{ RoutingStore }

func (awayRoutes) GetRoutesForHost(context.Context, string) ([]RouteConfig, error) {
	return nil, errors.New("connection refused")
}

func TestAServiceIsNotMissingWhileTheDatabaseIsAway(t *testing.T) {
	manager := NewManager(awayRoutes{}, NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{})
	for host, want := range map[string]int{"app.example.com": http.StatusServiceUnavailable, strings.Repeat("a", 300): http.StatusNotFound} {
		rec := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.Host = host
		manager.Handler().ServeHTTP(rec, request)
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", host, rec.Code, want)
		}
	}
}
