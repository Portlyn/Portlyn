package proxy

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"

	"portlyn/internal/accesslog"
	"portlyn/internal/audit"
	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/limits"
	"portlyn/internal/routing"
)

type fakePlaces map[string]geoip.Place

func (f fakePlaces) Find(addr netip.Addr) geoip.Place {
	place := f[addr.String()]
	place.HasCountries, place.HasOperators = f != nil, f != nil
	return place
}

type auditSink struct {
	mu     sync.Mutex
	events []audit.AuditEvent
}

func (s *auditSink) WriteEvent(_ context.Context, event audit.AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, event)
	return nil
}

func TestRefusalNamesTheLimitInLogAndAudit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer upstream.Close()
	france := geoip.Place{Country: "FR", ASN: 64500, Operator: "Example Net"}
	for name, tc := range map[string]struct {
		config routing.RouteConfig
		places fakePlaces
		status int
		reason string
	}{
		"let in":          {routing.RouteConfig{}, fakePlaces{"203.0.113.5": france}, 200, "upstream"},
		"blocked network": {routing.RouteConfig{BlockCIDRs: []string{"203.0.113.0/24"}}, fakePlaces{"203.0.113.5": france}, 403, "blocked_network"},
		"other network":   {routing.RouteConfig{AllowCIDRs: []string{"192.0.2.1"}}, fakePlaces{"203.0.113.5": france}, 403, "network_not_allowed"},
		"country":         {routing.RouteConfig{AllowedCountries: []string{"DE"}}, fakePlaces{"203.0.113.5": france}, 403, "country_not_allowed"},
		"operator":        {routing.RouteConfig{BlockedASNs: []uint{64500}}, fakePlaces{"203.0.113.5": france}, 403, "blocked_operator"},
		"no database":     {routing.RouteConfig{BlockedASNs: []uint{64500}}, nil, 503, "no_country_database"},
	} {
		t.Run(name, func(t *testing.T) {
			recorder, err := accesslog.New(accesslog.Options{Capacity: 10})
			if err != nil {
				t.Fatal(err)
			}
			sink := &auditSink{}
			config := tc.config
			config.ID, config.ServiceID, config.ServiceName, config.Host, config.Path, config.TargetURL = "1", 1, "photos", "app.example.com", "/", upstream.URL
			config.Service = domain.Service{ID: 1, Name: "photos", Domain: domain.Domain{Name: "app.example.com"}}
			config.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModePublic}
			manager := NewManager(newFakeRoutingStore(config), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, audit.NewLogger(sink), nil, nil, ManagerOptions{
				AccessLog: recorder,
				Limits:    limits.Checker{Places: tc.places},
			})
			req := httptest.NewRequest(http.MethodGet, "http://app.example.com/page", nil)
			req.RemoteAddr = "203.0.113.5:4711"
			rec := httptest.NewRecorder()
			manager.Handler().ServeHTTP(rec, req)

			entry := recorder.List(accesslog.Filter{}, 1)[0]
			want := france
			if tc.places == nil {
				want = geoip.Place{}
			}
			if rec.Code != tc.status || entry.Reason != tc.reason || entry.Country != want.Country || entry.ASN != want.ASN || entry.Operator != want.Operator {
				t.Fatalf("got %d %+v", rec.Code, entry)
			}
			if tc.status == 200 {
				return
			}
			if len(sink.events) != 1 {
				t.Fatalf("got %d audit entries", len(sink.events))
			}
			raw, _ := json.Marshal(sink.events[0].Details)
			var details struct {
				Reason, Country, Operator string
				ASN                       uint32
			}
			if err := json.Unmarshal(raw, &details); err != nil || details.Reason != tc.reason || details.Country != want.Country || details.ASN != want.ASN || details.Operator != want.Operator {
				t.Fatalf("audit entry %s", raw)
			}
		})
	}
}

func TestOwnAPILearnsTheClientBehindATrustedProxy(t *testing.T) {
	received := make(chan string, 1)
	api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { received <- r.Header.Get("X-Forwarded-For") }))
	defer api.Close()
	manager := NewManager(newFakeRoutingStore(), nil, nil, nil, nil, nil, nil, ManagerOptions{
		AdminHost:         "hub.example.com",
		AdminAPITargetURL: api.URL,
		TrustedProxyCIDRs: []string{"10.10.11.14/32"},
	})
	for peer, want := range map[string]string{
		"10.10.11.14:5000": "77.67.9.200, 10.10.11.14",
		"203.0.113.5:5000": "203.0.113.5, 203.0.113.5",
	} {
		req := httptest.NewRequest(http.MethodGet, "http://hub.example.com/api/v1/me", nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-For", "77.67.9.200")
		manager.Handler().ServeHTTP(httptest.NewRecorder(), req)
		if got := <-received; got != want {
			t.Errorf("from %s: got %q, want %q", peer, got, want)
		}
	}
}
