package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func answerError(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": code}})
}

func joiningAgent(srv *httptest.Server, token string, store func(*agentState) error) *agent {
	return &agent{
		hub:        &hubClient{http: srv.Client(), api: srv.URL},
		name:       "edge",
		token:      func() (string, error) { return token, nil },
		store:      store,
		retryStart: time.Millisecond,
		state:      &agentState{},
	}
}

func TestJoinRetriesBootstrapWithoutReenrolling(t *testing.T) {
	var enrolls, bootstraps atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/nodes/enroll":
			if enrolls.Add(1) > 1 {
				answerError(w, http.StatusUnauthorized, "invalid_enrollment_token")
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"node": map[string]any{"id": 7}, "heartbeat_token": "hb"})
		case strings.HasSuffix(r.URL.Path, "/wg-bootstrap"):
			if r.Header.Get("Authorization") != "Bearer hb" {
				answerError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
			if bootstraps.Add(1) < 3 {
				answerError(w, http.StatusPreconditionFailed, "tunnel_not_configured")
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tunnel_ip": "10.42.0.2", "server_public_key": "pub", "server_endpoint": "hub:51820"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var saved []agentState
	a := joiningAgent(srv, "TOKEN", func(s *agentState) error { saved = append(saved, *s); return nil })
	if err := a.join(context.Background()); err != nil {
		t.Fatalf("join: %v", err)
	}
	if !a.state.provisioned() || a.state.NodeID != 7 || a.state.TunnelIP != "10.42.0.2" {
		t.Fatalf("unexpected state %+v", a.state)
	}
	if enrolls.Load() != 1 || bootstraps.Load() != 3 {
		t.Fatalf("%d enrollments, %d bootstraps", enrolls.Load(), bootstraps.Load())
	}
	if len(saved) < 2 || saved[1].NodeID != 7 || saved[1].HeartbeatToken != "hb" || saved[1].TunnelIP != "" {
		t.Fatalf("expected the enrollment to be saved before bootstrapping, got %+v", saved)
	}
}

func TestJoinStopsWhenOnlyAPersonCanHelp(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.HasSuffix(r.URL.Path, "/wg-bootstrap") {
			answerError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		answerError(w, http.StatusUnauthorized, "invalid_enrollment_token")
	}))
	defer srv.Close()
	store := func(*agentState) error { return nil }

	if err := joiningAgent(srv, "USED", store).join(context.Background()); !errors.Is(err, errBadToken) || calls.Load() != 1 {
		t.Fatalf("used token: %v after %d calls", err, calls.Load())
	}
	if err := joiningAgent(srv, "", store).join(context.Background()); !errors.Is(err, errNoToken) || !cannotStart(err) {
		t.Fatalf("no token: %v", err)
	}
	gone := joiningAgent(srv, "", store)
	gone.state = &agentState{NodeID: 3, HeartbeatToken: "stale", WGPrivateKey: "k", WGPublicKey: "p"}
	if err := gone.join(context.Background()); !errors.Is(err, errUnknown) {
		t.Fatalf("deleted node: %v", err)
	}
	calls.Store(0)
	full := joiningAgent(srv, "FRESH", func(*agentState) error { return errors.New("read-only file system") })
	if err := full.join(context.Background()); !cannotStart(err) || calls.Load() != 0 {
		t.Fatalf("the token was spent although nothing can be saved: %v", err)
	}
}

func TestARefusalOfSomethingElseDoesNotSpendTheToken(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "<h1>Not found</h1>", http.StatusNotFound)
			return
		}
		answerError(w, http.StatusUnauthorized, "invalid_enrollment_token")
	}))
	defer srv.Close()
	err := joiningAgent(srv, "TOKEN", func(*agentState) error { return nil }).join(context.Background())
	if !errors.Is(err, errBadToken) || calls.Load() != 2 {
		t.Fatalf("%v after %d calls", err, calls.Load())
	}
}
