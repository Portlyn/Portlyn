package audit

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"portlyn/internal/domain"
)

type stubWebhookStore struct {
	mu    sync.Mutex
	hooks []domain.AuditWebhook
	fires []domain.AuditWebhook
}

func (s *stubWebhookStore) ActiveByEvent(ctx context.Context, action string) ([]domain.AuditWebhook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]domain.AuditWebhook{}, s.hooks...)
	return out, nil
}

func (s *stubWebhookStore) RecordDelivery(_ context.Context, id uint, _ time.Time, status int, message string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fires = append(s.fires, domain.AuditWebhook{ID: id, LastStatus: status, LastError: message})
	return nil
}

func TestWebhookDispatcherFiresGenericPayload(t *testing.T) {
	received := make(chan map[string]any, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var payload map[string]any
		_ = json.Unmarshal(body, &payload)
		received <- payload
		if r.Header.Get("X-Portlyn-Signature") == "" {
			t.Errorf("missing signature header")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	stub := &stubWebhookStore{hooks: []domain.AuditWebhook{
		{ID: 1, URL: server.URL, Format: "generic", SecretEncrypted: "abc", Active: true, EventTypes: domain.JSONStringSlice{"login_succeeded"}},
	}}
	disp := NewWebhookDispatcher(stub, false)
	disp.client = server.Client()
	disp.Dispatch(context.Background(), domain.AuditLog{
		Timestamp:    time.Now().UTC(),
		Action:       "login_succeeded",
		ResourceType: "auth",
	}, map[string]any{"email": "x@example.test"})

	select {
	case payload := <-received:
		if payload["event"] != "login_succeeded" {
			t.Fatalf("unexpected event: %v", payload)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("webhook never fired")
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		stub.mu.Lock()
		fired := len(stub.fires)
		stub.mu.Unlock()
		if fired > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("webhook update never recorded")
}

func TestWebhookDispatcherFiltersEvents(t *testing.T) {
	stub := &stubWebhookStore{hooks: []domain.AuditWebhook{
		{ID: 1, URL: "http://127.0.0.1:0", Format: "generic", Active: true, EventTypes: domain.JSONStringSlice{"other_event"}},
	}}
	hooks, err := stub.ActiveByEvent(context.Background(), "other_event")
	if err != nil || len(hooks) != 1 {
		t.Fatalf("expected 1 hook, got %d (err=%v)", len(hooks), err)
	}
}

func TestWebhooksTryAgainWhenTheOtherSideIsDown(t *testing.T) {
	answers := []int{http.StatusServiceUnavailable, http.StatusOK}
	var bodies []string
	var mu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		bodies = append(bodies, string(body))
		w.WriteHeader(answers[min(len(bodies), len(answers))-1])
	}))
	defer server.Close()
	stub := &stubWebhookStore{}
	dispatcher := NewWebhookDispatcher(stub, true)
	dispatcher.client, dispatcher.pauses = server.Client(), []time.Duration{time.Millisecond, time.Millisecond}
	payload := webhookPayload{Event: "service_down", Details: map[string]any{"message": "Jellyfin does not answer."}}

	dispatcher.fire(domain.AuditWebhook{ID: 1, URL: server.URL, Format: "ntfy"}, payload)
	if len(bodies) != 2 || bodies[1] != "Jellyfin does not answer." || stub.fires[1].LastStatus != http.StatusOK || stub.fires[1].LastError != "" {
		t.Fatalf("%q %+v", bodies, stub.fires)
	}

	bodies, answers = nil, []int{http.StatusNotFound}
	dispatcher.fire(domain.AuditWebhook{ID: 1, URL: server.URL, Format: "discord"}, payload)
	if len(bodies) != 1 || !strings.Contains(bodies[0], `"content":"Jellyfin does not answer."`) {
		t.Fatalf("%q", bodies)
	}
}

func TestAFloodOfEventsDoesNotPileUp(t *testing.T) {
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	dispatcher := NewWebhookDispatcher(&stubWebhookStore{}, true)
	dispatcher.client, dispatcher.pauses, dispatcher.waiting = server.Client(), []time.Duration{300 * time.Millisecond}, make(chan struct{}, 2)
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			dispatcher.fire(domain.AuditWebhook{ID: 1, URL: server.URL}, webhookPayload{Event: "login_failed"})
		})
	}
	all.Wait()
	if got := sent.Load(); got < 20 || got > 30 {
		t.Fatalf("%d deliveries, want 20 and a few more tries", got)
	}
	if len(dispatcher.waiting) != 0 {
		t.Fatal("a place was not given back")
	}
}
