package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"portlyn/internal/domain"
)

var preflightHeader = http.Header{"Origin": {"https://app.example.com"}, "Access-Control-Request-Method": {"PUT"}}

func TestPreflightDoesNotShowThePage(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Set-Cookie", "app=1")
		w.Header().Set("Link", "</private>; rel=next")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "private page")
	}))
	defer app.Close()

	rec := newGate(t, ManagerOptions{}, protectedRoute(app.URL)).serve(http.MethodOptions, "https://wiki.other.test/", preflightHeader)
	if rec.Code != http.StatusAccepted || rec.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" || rec.Header().Get("Vary") != "Origin" {
		t.Fatalf("the answer of the app is lost: %d %v", rec.Code, rec.Header())
	}
	if rec.Body.Len() != 0 || rec.Header().Get("Set-Cookie") != "" || rec.Header().Get("Link") != "" {
		t.Fatalf("a stranger reads %q with %v", rec.Body.String(), rec.Header())
	}

	open := protectedRoute(app.URL)
	open.EffectivePolicy.AccessMode = domain.AccessModePublic
	if rec := newGate(t, ManagerOptions{}, open).serve(http.MethodOptions, "https://wiki.other.test/", preflightHeader); rec.Body.String() != "private page" {
		t.Fatalf("the answer of a public service was changed: %q", rec.Body.String())
	}
}

func TestPreflightDoesNotShowThePageOfSeveralTargets(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://app.example.com")
		_, _ = io.WriteString(w, "private page")
	}))
	defer app.Close()
	route := protectedRoute(app.URL)
	route.Service.Targets = []domain.ServiceTarget{{ID: 1, URL: app.URL}, {ID: 2, URL: app.URL + "/second"}}
	route.Service.TargetURL, route.Service.SpreadTargets = app.URL, true

	rec := newGate(t, ManagerOptions{}, route).serve(http.MethodOptions, "https://wiki.other.test/", preflightHeader)
	if rec.Code != http.StatusOK || rec.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("the answer of the app is lost: %d %v", rec.Code, rec.Header())
	}
	if rec.Body.Len() != 0 || rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("a stranger reads %q with %v", rec.Body.String(), rec.Header())
	}
}

func TestStrangersCannotCloseAService(t *testing.T) {
	var fail atomic.Bool
	arrived := make(chan struct{}, 8)
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions && !fail.Load() {
			arrived <- struct{}{}
			<-r.Context().Done()
			return
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer app.Close()
	gate := newGate(t, ManagerOptions{}, protectedRoute(app.URL))
	_, handover := gate.signIn(t, "lena@example.com", "wiki.other.test", "/")

	for range 4 {
		ctx, hangUp := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodOptions, "https://wiki.other.test/", nil).WithContext(ctx)
		req.Header = preflightHeader.Clone()
		go func() {
			select {
			case <-arrived:
			case <-time.After(5 * time.Second):
			}
			hangUp()
		}()
		gate.manager.Handler().ServeHTTP(httptest.NewRecorder(), req)
	}
	fail.Store(true)
	for range 4 {
		gate.serve(http.MethodOptions, "https://wiki.other.test/", preflightHeader)
	}
	if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", nil, hostCookie(t, handover)); rec.Code != http.StatusOK {
		t.Fatalf("closed for everybody: %d %s", rec.Code, rec.Body.String())
	}
}

func TestHangingUpIsNotAFailureOfTheApp(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
		}
	}))
	defer app.Close()
	open := protectedRoute(app.URL)
	open.EffectivePolicy.AccessMode = domain.AccessModePublic
	gate := newGate(t, ManagerOptions{}, open)
	for range 4 {
		ctx, hangUp := context.WithTimeout(context.Background(), 20*time.Millisecond)
		gate.manager.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "https://wiki.other.test/slow", nil).WithContext(ctx))
		hangUp()
	}
	if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", nil); rec.Code != http.StatusOK {
		t.Fatalf("closed for everybody: %d %s", rec.Code, rec.Body.String())
	}
}
