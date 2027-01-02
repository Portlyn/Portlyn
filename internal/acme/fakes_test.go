package acme

import (
	"context"
	"errors"
	"net/netip"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/dnscheck"
	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/store/storetest"
)

type fakeNames struct {
	mu     sync.Mutex
	states map[string]dnscheck.State
	reach  map[string]bool
	public []netip.Addr
}

func (f *fakeNames) set(name string, state dnscheck.State, reachable bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.states[name], f.reach[name] = state, reachable
}

func (f *fakeNames) Check(_ context.Context, name string) dnscheck.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	state, ok := f.states[name]
	if !ok {
		state = dnscheck.StateMissing
	}
	status := dnscheck.Status{Name: name, State: state, Addresses: []netip.Addr{}}
	if state != dnscheck.StateMissing {
		status.Addresses = append(status.Addresses, netip.MustParseAddr("198.51.100.9"))
	}
	return status
}

func (f *fakeNames) CheckAll(ctx context.Context, names []string) []dnscheck.Status {
	var out []dnscheck.Status
	for _, name := range names {
		out = append(out, f.Check(ctx, name))
	}
	return out
}

func (f *fakeNames) Public(context.Context) ([]netip.Addr, bool) { return f.public, false }

func (f *fakeNames) Reach(_ context.Context, status dnscheck.Status) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reach[status.Name]
}

func (f *fakeNames) Zone(context.Context, string) (string, []string, error) {
	return "", nil, errors.New("nobody knows")
}

func (f *fakeNames) NameServers(context.Context, string) []string { return nil }

func (f *fakeNames) Forget(...string) {}

// fakeAuthority issues what it is asked for, or answers with an error.
type fakeAuthority struct {
	mu     sync.Mutex
	err    error
	asked  []string
	forced int
	block  chan struct{}
}

func (f *fakeAuthority) answer(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeAuthority) names() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

type testHub struct {
	*Manager
	db        *gorm.DB
	outside   *fakeNames
	authority *fakeAuthority
}

func newTestHub(t *testing.T, change ...func(*config.Config)) *testHub {
	t.Helper()
	cfg := config.Config{
		DatabaseDriver:  "sqlite",
		DatabasePath:    filepath.Join(t.TempDir(), "portlyn.db"),
		JWTSecret:       "12345678901234567890123456789012",
		ProxyHTTPSAddr:  ":443",
		ACMEEnabled:     true,
		ACMERenewWithin: 30 * 24 * time.Hour,
	}
	for _, fn := range change {
		fn(&cfg)
	}
	storetest.Migrated(t, cfg.DatabasePath)
	db, err := store.NewDatabase(cfg)
	if err != nil {
		t.Fatalf("new database: %v", err)
	}
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return attachTestHub(t, cfg, db)
}

func attachTestHub(t *testing.T, cfg config.Config, db *gorm.DB) *testHub {
	t.Helper()
	if err := store.NewAppSettingsStore(db).SeedDefaults(context.Background(), cfg); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	manager, err := NewManager(cfg, db, store.NewCertificateStore(db), store.NewDomainStore(db), store.NewDNSProviderStore(db), nil)
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	hub := &testHub{
		Manager:   manager,
		db:        db,
		outside:   &fakeNames{states: map[string]dnscheck.State{}, reach: map[string]bool{}, public: []netip.Addr{netip.MustParseAddr("203.0.113.5")}},
		authority: &fakeAuthority{},
	}
	hub.SetOutside(hub.outside, func(ctx context.Context, item *domain.Certificate, name string, force bool) error {
		hub.authority.mu.Lock()
		hub.authority.asked = append(hub.authority.asked, name)
		if force {
			hub.authority.forced++
		}
		err, block := hub.authority.err, hub.authority.block
		hub.authority.mu.Unlock()
		if block != nil {
			<-block
		}
		if err != nil {
			return err
		}
		certPEM, keyPEM := selfSignedPEM(t, []string{name}, time.Now().Add(90*24*time.Hour))
		return hub.tlsStore.StorePEM(ctx, name, "fake", certPEM, keyPEM, nil)
	})
	t.Cleanup(func() {
		manager.Stop()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return hub
}

func (h *testHub) settle() { h.jobs.wg.Wait() }

func (h *testHub) domain(t *testing.T, name string) domain.Domain {
	t.Helper()
	item := &domain.Domain{Name: name, Type: "root"}
	if err := h.domains.Create(context.Background(), item); err != nil {
		t.Fatalf("create domain: %v", err)
	}
	return *item
}

func (h *testHub) service(t *testing.T, base domain.Domain, subdomain string) domain.Service {
	t.Helper()
	item := &domain.Service{Name: subdomain + " app", DomainID: base.ID, Subdomain: subdomain, Path: "/", TargetURL: "http://10.0.0.1", TLSMode: "offload", Enabled: true}
	if err := h.services.Create(context.Background(), item); err != nil {
		t.Fatalf("create service: %v", err)
	}
	stored, err := h.services.GetByID(context.Background(), item.ID)
	if err != nil {
		t.Fatalf("load service: %v", err)
	}
	return *stored
}

func (h *testHub) provider(t *testing.T, name string, zones ...string) domain.DNSProvider {
	t.Helper()
	item := &domain.DNSProvider{Name: name, Type: domain.DNSProviderTypeCloudflare, IsActive: true, Zones: zones}
	if err := h.dnsProviders.Create(context.Background(), item); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	return *item
}

func (h *testHub) only(t *testing.T) domain.Certificate {
	t.Helper()
	items, err := h.certificates.List(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("expected one certificate, got %d (%v)", len(items), err)
	}
	return items[0]
}
