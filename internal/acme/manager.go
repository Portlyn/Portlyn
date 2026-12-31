package acme

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/dnscheck"
	"portlyn/internal/domain"
	"portlyn/internal/observability"
	"portlyn/internal/store"
)

type Manager struct {
	cfg          config.Config
	certificates *store.CertificateStore
	domains      *store.DomainStore
	dnsProviders *store.DNSProviderStore
	services     *store.ServiceStore
	settings     *store.AppSettingsStore
	tlsStore     *DBCertificateStore
	storage      *CertMagicStorage
	names        Names
	reach        dnscheck.Reach
	logger       *slog.Logger

	httpMagic      *certmagic.Config
	httpACMEIssuer *certmagic.ACMEIssuer
	obtain         Obtain

	jobs     jobs
	https    httpsState
	redirect redirectState

	clientCerts clientCertificates

	mu         sync.RWMutex
	staticCert *tls.Certificate
	staticLeaf *x509.Certificate
	metrics    *observability.Metrics
	statusHook func(ctx context.Context, cert *domain.Certificate, previousStatus string)

	selfSignedMu    sync.RWMutex
	selfSignedCache map[string]*tls.Certificate
}

// Names tells where host names lead.
type Names interface {
	Check(ctx context.Context, name string) dnscheck.Status
	CheckAll(ctx context.Context, names []string) []dnscheck.Status
	Public(ctx context.Context) (addresses []netip.Addr, fixed bool)
	Reach(ctx context.Context, status dnscheck.Status) bool
	Zone(ctx context.Context, name string) (zone string, nameServers []string, err error)
	NameServers(ctx context.Context, name string) []string
	Forget(names ...string)
}

// Obtain gets a certificate for one name and stores it.
type Obtain func(ctx context.Context, item *domain.Certificate, name string, force bool) error

type Status struct {
	Level   string
	Summary string
	Reason  string
}

type SecretMigrationSummary struct {
	CertMagicPrivateKeys int
	StoredTLSPrivateKeys int
}

func NewManager(cfg config.Config, db *gorm.DB, certificateStore *store.CertificateStore, domainStore *store.DomainStore, dnsProviderStore *store.DNSProviderStore, metrics *observability.Metrics) (*Manager, error) {
	manager := &Manager{
		cfg:             cfg,
		certificates:    certificateStore,
		domains:         domainStore,
		dnsProviders:    dnsProviderStore,
		services:        store.NewServiceStore(db),
		settings:        store.NewAppSettingsStore(db),
		tlsStore:        NewDBCertificateStore(db, cfg.DataEncryptionSecrets()),
		storage:         NewCertMagicStorage(db, 30*time.Second, cfg.DataEncryptionSecrets()),
		metrics:         metrics,
		logger:          slog.Default(),
		reach:           dnscheck.NewReach(cfg.SessionBridgeSecret),
		selfSignedCache: make(map[string]*tls.Certificate),
	}
	manager.settings.SetDataEncryptionSecrets(cfg.DataEncryptionSecrets())
	manager.names = dnscheck.NewChecker(cfg.SessionBridgeSecret, manager.addressHints)
	manager.obtain = manager.obtainOverACME
	manager.jobs.init()

	if err := manager.loadStaticCertificate(); err != nil {
		return nil, err
	}

	if cfg.ACMEEnabled {
		magic, issuer, err := manager.newHTTPChallengeConfig()
		if err != nil {
			return nil, err
		}
		manager.httpMagic = magic
		manager.httpACMEIssuer = issuer
	}

	return manager, nil
}

// ChallengeHandler answers the certificate authority and the question of the hub
// to itself. Everything else goes on.
func (m *Manager) ChallengeHandler(next http.Handler) http.Handler {
	if m.httpACMEIssuer != nil {
		next = m.httpACMEIssuer.HTTPChallengeHandler(next)
	}
	return m.reach.Handler(next)
}

func (m *Manager) Names() Names { return m.names }

// SetOutside replaces what the manager asks on the internet, for tests.
func (m *Manager) SetOutside(names Names, obtain Obtain) {
	m.names, m.obtain = names, obtain
}

func (m *Manager) MigrateStoredSecrets(ctx context.Context) (SecretMigrationSummary, error) {
	summary := SecretMigrationSummary{}
	certMagicCount, err := m.storage.MigrateSensitiveValues(ctx)
	if err != nil {
		return summary, err
	}
	summary.CertMagicPrivateKeys = certMagicCount

	tlsCount, err := m.tlsStore.MigrateStoredPrivateKeys(ctx)
	if err != nil {
		return summary, err
	}
	summary.StoredTLSPrivateKeys = tlsCount
	return summary, nil
}

func (m *Manager) PurgeCertificateData(ctx context.Context, names []string) error {
	var firstErr error
	for _, raw := range names {
		name := normalizeDomain(raw)
		if name == "" {
			continue
		}
		if err := m.tlsStore.DeleteCertificate(ctx, name); err != nil && firstErr == nil {
			firstErr = err
		}
		if err := m.storage.DeleteCertificatesForDomain(ctx, name); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (m *Manager) SetStatusChangeHook(hook func(ctx context.Context, cert *domain.Certificate, previousStatus string)) {
	m.statusHook = hook
}

func (m *Manager) HasHTTPS() bool {
	return m.cfg.ProxyHTTPSAddr != "" && (m.HasStaticCertificate() || m.Active())
}

func (m *Manager) HasStaticCertificate() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.staticCert != nil
}

func (m *Manager) Status(context.Context) Status {
	switch {
	case m.https.suspended.Load():
		return Status{Level: "warn", Summary: "The port for HTTPS is used by another program", Reason: "https_port_taken"}
	case m.Active():
		return Status{Level: "ok", Summary: "ACME manager ready", Reason: "acme_ready"}
	case m.HasStaticCertificate():
		return Status{Level: "ok", Summary: "Static TLS certificate loaded", Reason: "static_tls"}
	default:
		return Status{Level: "warn", Summary: "TLS is disabled or ACME is not configured", Reason: "tls_disabled"}
	}
}

func (m *Manager) loadStaticCertificate() error {
	if m.cfg.TLSCertFile == "" || m.cfg.TLSKeyFile == "" {
		return nil
	}

	cert, err := tls.LoadX509KeyPair(m.cfg.TLSCertFile, m.cfg.TLSKeyFile)
	if err != nil {
		return err
	}
	pemBytes, err := os.ReadFile(filepath.Clean(m.cfg.TLSCertFile))
	if err != nil {
		return err
	}
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return fmt.Errorf("failed to decode certificate PEM")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return err
	}
	cert.Leaf = leaf

	m.mu.Lock()
	m.staticCert = &cert
	m.staticLeaf = leaf
	m.mu.Unlock()
	return nil
}
