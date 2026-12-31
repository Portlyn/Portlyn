package acme

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/caddyserver/certmagic"
	"github.com/libdns/libdns"

	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
	"portlyn/internal/secureconfig"
)

// SyncCertificate brings one certificate up to date and stores the result. A
// certificate in the state "renewing" is replaced even when it is still valid.
// A failed attempt is part of the result, the error is for the database.
func (m *Manager) SyncCertificate(ctx context.Context, item *domain.Certificate) (*domain.Certificate, error) {
	started, now := time.Now(), time.Now().UTC()
	previousStatus, force := item.Status, item.Status == domain.CertificateStatusRenewing
	if item.Domain.Name == "" {
		loaded, err := m.domains.GetByID(ctx, item.DomainID)
		if err != nil {
			return nil, err
		}
		item.Domain = *loaded
	}

	leaf, err := m.bringUpToDate(ctx, item, force)
	if err != nil {
		if ctx.Err() == context.Canceled {
			return nil, ctx.Err()
		}
		failure := classify(err, item)
		m.logger.Warn("certificate not issued", "certificate_id", item.ID, "name", firstCertificateName(item), "code", failure.Code, "error", err)
		item.Status = domain.CertificateStatusFailed
		item.LastError = failure.Message
		item.FailureCode = failure.Code
		item.FailureCount++
		next := failure.nextAttempt(item.FailureCount, now)
		item.NextAttemptAt = &next
	} else {
		issued := leaf.NotBefore.UTC()
		item.IssuedAt = &issued
		item.ExpiresAt = leaf.NotAfter.UTC()
		item.NextRenewalAt = m.nextRenewal(leaf)
		item.LastError, item.FailureCode, item.FailureCount = "", "", 0
		item.Status = m.statusOf(item.ExpiresAt, now)
		item.NextAttemptAt = nil
		if item.Status == domain.CertificateStatusExpiringSoon {
			next := now.Add(renewedRecheckWait)
			item.NextAttemptAt = &next
		}
	}
	item.Step = ""
	item.LastCheckedAt = &now

	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := m.certificates.SaveResult(saveCtx, item); err != nil {
		return nil, err
	}
	m.recordSync(started, item)
	if m.statusHook != nil && item.Status != previousStatus {
		m.statusHook(saveCtx, item, previousStatus)
	}
	return item, nil
}

func (m *Manager) bringUpToDate(ctx context.Context, item *domain.Certificate, force bool) (*x509.Certificate, error) {
	names := certificateNames(item)
	if len(names) == 0 {
		return nil, &Failure{Code: domain.CertificateFailureOther, Message: "The certificate has no name"}
	}
	if !item.Imported {
		if !m.Active() {
			m.mu.RLock()
			defer m.mu.RUnlock()
			if m.staticLeaf != nil {
				return m.staticLeaf, nil
			}
			return nil, &Failure{Code: domain.CertificateFailureTurnedOff, Message: "Automatic certificates are turned off on this server"}
		}
		if err := m.prepare(ctx, item, names); err != nil {
			return nil, err
		}
		m.setStep(ctx, item, domain.CertificateStepOrder)
		for _, name := range names {
			if err := m.obtain(ctx, item, name, force); err != nil {
				return nil, &nameError{name, err}
			}
		}
	}
	cert, err := m.tlsStore.LoadCertificate(ctx, names[0])
	if err != nil {
		return nil, err
	}
	if cert.Leaf == nil {
		return nil, errors.New("the stored certificate cannot be read")
	}
	return cert.Leaf, nil
}

func (m *Manager) setStep(ctx context.Context, item *domain.Certificate, step string) {
	if item.Step == step || item.ID == 0 {
		return
	}
	item.Step = step
	if err := m.certificates.SetStep(ctx, item.ID, step); err != nil {
		m.logger.Warn("saving the progress of a certificate failed", "certificate_id", item.ID, "error", err)
	}
}

func (m *Manager) obtainOverACME(ctx context.Context, item *domain.Certificate, name string, force bool) error {
	magic, issuer, stop, err := m.configForCertificate(ctx, item, name)
	if err != nil {
		return err
	}
	defer stop()
	if force {
		err = magic.RenewCertSync(ctx, name, true)
	} else {
		err = magic.ManageSync(ctx, []string{name})
	}
	if err != nil {
		return err
	}
	return m.keepIssued(ctx, issuer.IssuerKey(), name)
}

func (m *Manager) newHTTPChallengeConfig() (*certmagic.Config, *certmagic.ACMEIssuer, error) {
	magic, issuer, _ := m.magicFor(certmagic.ACMEIssuer{CA: certificateAuthorityURL(domain.CertificateIssuerLetsEncryptProd, m.cfg.ACMECAURL)})
	return magic, issuer, nil
}

func (m *Manager) magicFor(template certmagic.ACMEIssuer) (*certmagic.Config, *certmagic.ACMEIssuer, func()) {
	template.DisableTLSALPNChallenge = true
	// The hub answers the challenge itself, behind a router often not on port 80.
	if _, port, err := net.SplitHostPort(m.cfg.ProxyHTTPAddr); err == nil {
		template.AltHTTPPort, _ = strconv.Atoi(port)
	}
	var magic *certmagic.Config
	cache := certmagic.NewCache(certmagic.CacheOptions{
		GetConfigForCert: func(certmagic.Certificate) (*certmagic.Config, error) {
			return magic, nil
		},
	})
	magic = certmagic.New(cache, certmagic.Config{Storage: m.storage})
	issuer := certmagic.NewACMEIssuer(magic, template)
	magic.Issuers = []certmagic.Issuer{issuer}
	return magic, issuer, cache.Stop
}

func (m *Manager) configForCertificate(ctx context.Context, item *domain.Certificate, name string) (*certmagic.Config, *certmagic.ACMEIssuer, func(), error) {
	template := certmagic.ACMEIssuer{
		CA:    certificateAuthorityURL(item.Issuer, m.cfg.ACMECAURL),
		Email: m.email(ctx),
	}
	if template.Email == "" {
		// Without an email the library asks for one on the terminal and waits. It
		// trims the space afterwards.
		template.Email = " "
	}
	if item.ChallengeType == domain.CertificateChallengeDNS01 {
		provider, err := m.dnsProviders.GetByID(ctx, *item.DNSProviderID)
		if err != nil {
			return nil, nil, nil, err
		}
		client, err := m.OpenProvider(provider)
		if err != nil {
			return nil, nil, nil, err
		}
		template.DNS01Solver = &certmagic.DNS01Solver{
			DNSManager: certmagic.DNSManager{
				DNSProvider:        recordWriter{client, func() { m.setStep(ctx, item, domain.CertificateStepWait) }},
				TTL:                2 * time.Minute,
				PropagationTimeout: client.Propagation(),
				// The resolver of the system may know another version of the domain.
				Resolvers: m.names.NameServers(ctx, name),
			},
		}
	}
	magic, issuer, stop := m.magicFor(template)
	return magic, issuer, stop, nil
}

// recordWriter reports when the provider accepted a record. From then on the
// name servers decide how long it takes.
type recordWriter struct {
	*dnsprovider.Client
	accepted func()
}

func (w recordWriter) AppendRecords(ctx context.Context, zone string, items []libdns.Record) ([]libdns.Record, error) {
	written, err := w.Client.AppendRecords(ctx, zone, items)
	if err == nil {
		w.accepted()
	}
	return written, err
}

// OpenProvider connects to the account of a DNS provider with its stored credentials.
func (m *Manager) OpenProvider(item *domain.DNSProvider) (*dnsprovider.Client, error) {
	var keys [][]byte
	for _, secret := range m.cfg.DataEncryptionSecrets() {
		keys = append(keys, []byte(secret))
	}
	config, err := secureconfig.DecryptJSONAuto(keys, item.ConfigEncrypted)
	if err != nil {
		return nil, fmt.Errorf("the credentials of %s cannot be read: %w", item.Name, err)
	}
	client, err := dnsprovider.Open(item.Type, config)
	if err != nil {
		return nil, &Failure{Code: domain.CertificateFailureProviderRefused, Message: err.Error()}
	}
	return client, nil
}

// keepIssued copies a certificate to where the handshake looks for it. One that
// somebody imported for the same name stays in place.
func (m *Manager) keepIssued(ctx context.Context, issuerKey, name string) error {
	name = normalizeDomain(name)
	imported, err := m.certificates.ImportedNames(ctx)
	if err != nil {
		return err
	}
	if imported[name] {
		return nil
	}
	certPEM, err := m.storage.Load(ctx, certmagic.StorageKeys.SiteCert(issuerKey, name))
	if err != nil {
		return err
	}
	keyPEM, err := m.storage.Load(ctx, certmagic.StorageKeys.SitePrivateKey(issuerKey, name))
	if err != nil {
		return err
	}
	meta, _ := m.storage.Load(ctx, certmagic.StorageKeys.SiteMeta(issuerKey, name))
	return m.tlsStore.StorePEM(ctx, name, issuerKey, certPEM, keyPEM, meta)
}

func firstCertificateName(item *domain.Certificate) string {
	names := certificateNames(item)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

func certificateNames(item *domain.Certificate) []string {
	names := make([]string, 0, len(item.SANs)+1)
	if strings.TrimSpace(item.PrimaryDomain) != "" {
		names = append(names, item.PrimaryDomain)
	} else if strings.TrimSpace(item.Domain.Name) != "" {
		names = append(names, item.Domain.Name)
	}
	for _, san := range item.SANs {
		if name := strings.TrimSpace(san.DomainName); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func certificateAuthorityURL(issuer, override string) string {
	if issuer == domain.CertificateIssuerLetsEncryptStaging {
		return "https://acme-staging-v02.api.letsencrypt.org/directory"
	}
	if strings.TrimSpace(override) != "" {
		return strings.TrimSpace(override)
	}
	return "https://acme-v02.api.letsencrypt.org/directory"
}

func (m *Manager) renewWithin() time.Duration {
	if m.cfg.ACMERenewWithin > 0 {
		return m.cfg.ACMERenewWithin
	}
	return 30 * 24 * time.Hour
}

// nextRenewal is the moment from which the hub renews: in its own window and
// not before two thirds of the lifetime are over.
func (m *Manager) nextRenewal(leaf *x509.Certificate) *time.Time {
	before := min(m.renewWithin(), leaf.NotAfter.Sub(leaf.NotBefore)/3)
	value := leaf.NotAfter.Add(-before).UTC()
	return &value
}

func (m *Manager) statusOf(expiresAt, now time.Time) string {
	if now.Add(m.renewWithin()).Before(expiresAt) {
		return domain.CertificateStatusIssued
	}
	return domain.CertificateStatusExpiringSoon
}

func (m *Manager) recordSync(started time.Time, item *domain.Certificate) {
	if m.metrics == nil {
		return
	}
	outcome := "success"
	if item.LastError != "" {
		outcome = "error"
	}
	m.metrics.ObserveACMEOperation("sync", outcome, time.Since(started))
	m.metrics.SetCertificateExpiry(firstCertificateName(item), item.ExpiresAt)
}
