package acme

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"portlyn/internal/dnscheck"
	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const enrollLock = "portlyn/enroll"

type wantedHost struct {
	host string
	base domain.Domain
}

// EnsureService requests the certificate that a service still lacks.
func (m *Manager) EnsureService(ctx context.Context, service domain.Service) ([]domain.Certificate, error) {
	if service.TLSMode != "offload" || service.Domain.ID == 0 {
		return nil, nil
	}
	return m.ensure(ctx, []wantedHost{{domain.ServiceHost(service), service.Domain}})
}

// EnsureDomain requests the certificates for a domain and its services. The name
// of the domain itself often leads to a website somewhere else, so without a DNS
// provider it only gets one when it leads here.
func (m *Manager) EnsureDomain(ctx context.Context, base domain.Domain) ([]domain.Certificate, error) {
	services, err := m.services.ListByDomainID(ctx, base.ID)
	if err != nil {
		return nil, err
	}
	var wanted []wantedHost
	for _, service := range services {
		if service.TLSMode == "offload" {
			wanted = append(wanted, wantedHost{domain.ServiceHost(service), base})
		}
	}
	// Browsers only follow the redirect with a certificate for the name they came to.
	if host := base.RedirectedHost(); host != "" {
		wanted = append(wanted, wantedHost{host, base})
	}
	provider, err := m.ProviderFor(ctx, base)
	if err != nil {
		return nil, err
	}
	if provider != nil {
		wanted = append(wanted, wantedHost{"*." + base.Name, base}, wantedHost{base.Name, base})
	} else if m.Active() && m.Certifiable(base.Name) {
		m.jobs.wg.Add(1)
		go func() {
			defer m.jobs.wg.Done()
			m.ensureIfHere(base)
		}()
	}
	created, err := m.ensure(ctx, wanted)
	if err == nil && len(created) > 0 && provider != nil {
		err = m.dropSuperseded(ctx, created)
	}
	return created, err
}

// dropSuperseded removes requests that never worked, once a certificate over DNS
// covers the same names.
func (m *Manager) dropSuperseded(ctx context.Context, created []domain.Certificate) error {
	all, err := m.certificates.List(ctx)
	if err != nil {
		return err
	}
	for _, item := range all {
		if item.Status != domain.CertificateStatusFailed || !item.ExpiresAt.IsZero() || item.ChallengeType != domain.CertificateChallengeHTTP01 {
			continue
		}
		if slices.ContainsFunc(certificateNames(&item), func(name string) bool { return !domain.HostCoveredByCertificates(name, created) }) {
			continue
		}
		if err := m.certificates.Delete(ctx, item.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (m *Manager) ensureIfHere(base domain.Domain) {
	ctx := m.jobs.ctx
	if m.names.Check(ctx, base.Name).State != dnscheck.StateHere {
		return
	}
	if _, err := m.ensure(ctx, []wantedHost{{base.Name, base}}); err != nil && ctx.Err() == nil {
		m.logger.Warn("requesting the certificate of a domain failed", "domain", base.Name, "error", err)
	}
}

// EnsureAll covers the dashboard and every service, after a start.
func (m *Manager) EnsureAll(ctx context.Context) error {
	if !m.Active() {
		return nil
	}
	wanted, err := m.wantedForDashboard(ctx)
	if err != nil {
		return err
	}
	services, err := m.services.List(ctx)
	if err != nil {
		return err
	}
	for _, service := range services {
		if service.TLSMode == "offload" && service.Domain.ID != 0 {
			wanted = append(wanted, wantedHost{domain.ServiceHost(service), service.Domain})
		}
	}
	domains, err := m.domains.List(ctx)
	if err != nil {
		return err
	}
	for _, base := range domains {
		if host := base.RedirectedHost(); host != "" {
			wanted = append(wanted, wantedHost{host, base})
		}
	}
	_, err = m.ensure(ctx, wanted)
	return err
}

// EnsureDashboard covers the dashboard, after its address was changed.
func (m *Manager) EnsureDashboard(ctx context.Context) ([]domain.Certificate, error) {
	if !m.Active() {
		return nil, nil
	}
	wanted, err := m.wantedForDashboard(ctx)
	if err != nil {
		return nil, err
	}
	return m.ensure(ctx, wanted)
}

// NeededByDashboard tells whether one of the certificates is for the address of
// the dashboard.
func (m *Manager) NeededByDashboard(ctx context.Context, items []domain.Certificate) bool {
	return slices.ContainsFunc(m.dashboardHosts(ctx), func(host string) bool { return domain.HostCoveredByCertificates(host, items) })
}

func (m *Manager) wantedForDashboard(ctx context.Context) ([]wantedHost, error) {
	var wanted []wantedHost
	for _, host := range m.dashboardHosts(ctx) {
		base, err := m.dashboardDomain(ctx, host)
		if err != nil {
			return nil, err
		}
		wanted = append(wanted, wantedHost{host, *base})
	}
	return wanted, nil
}

func (m *Manager) dashboardHosts(ctx context.Context) []string {
	addresses := []string{m.cfg.FrontendBaseURL}
	if settings, err := m.settings.Get(ctx); err == nil {
		addresses = append(addresses, settings.FrontendBaseURL)
	}
	var hosts []string
	for _, address := range addresses {
		parsed, err := url.Parse(strings.TrimSpace(address))
		if err != nil {
			continue
		}
		if host := normalizeDomain(parsed.Hostname()); m.Certifiable(host) && !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func (m *Manager) dashboardDomain(ctx context.Context, host string) (*domain.Domain, error) {
	known, err := m.domains.GetByName(ctx, host)
	if err == nil || !errors.Is(err, store.ErrNotFound) {
		return known, err
	}
	kind := "root"
	if strings.Count(host, ".") > 1 {
		kind = "subdomain"
	}
	item := &domain.Domain{Name: host, Type: kind}
	if err := m.domains.Create(ctx, item); err != nil {
		// Another hub was faster.
		return m.domains.GetByName(ctx, host)
	}
	m.logger.Info("domain of the dashboard registered", "host", host)
	return item, nil
}

func (m *Manager) ensure(ctx context.Context, wanted []wantedHost) ([]domain.Certificate, error) {
	wanted = slices.DeleteFunc(wanted, func(item wantedHost) bool { return !m.Certifiable(item.host) })
	if len(wanted) == 0 || !m.Active() {
		return nil, nil
	}
	if err := m.storage.Lock(ctx, enrollLock); err != nil {
		return nil, err
	}
	defer func() { _ = m.storage.Unlock(context.WithoutCancel(ctx), enrollLock) }()

	known, err := m.certificates.List(ctx)
	if err != nil {
		return nil, err
	}
	var created []domain.Certificate
	for _, item := range wanted {
		host := normalizeDomain(item.host)
		if domain.HostCoveredByCertificates(host, known) {
			continue
		}
		provider, err := m.ProviderFor(ctx, item.base)
		if err != nil {
			return created, err
		}
		plan := planFor(host, item.base, provider)
		if plan == nil {
			m.logger.Info("a wildcard needs a DNS provider for its certificate", "host", host)
			continue
		}
		if err := m.certificates.Create(ctx, plan); err != nil {
			return created, err
		}
		m.logger.Info("certificate requested", "host", host, "challenge", plan.ChallengeType)
		known = append(known, *plan)
		created = append(created, *plan)
	}
	for _, item := range created {
		m.Request(item.ID)
	}
	return created, nil
}

// planFor decides which certificate a host gets. With a DNS provider one covers
// the whole domain, so later services are ready at once.
func planFor(host string, base domain.Domain, provider *domain.DNSProvider) *domain.Certificate {
	item := &domain.Certificate{
		DomainID:          base.ID,
		PrimaryDomain:     host,
		Type:              domain.CertificateTypeSingle,
		Status:            domain.CertificateStatusPending,
		ChallengeType:     domain.CertificateChallengeHTTP01,
		Issuer:            domain.CertificateIssuerLetsEncryptProd,
		RenewalWindowDays: 30,
		IsAutoRenew:       true,
	}
	if provider == nil {
		if domain.IsWildcardHost(host) {
			return nil
		}
		return item
	}
	item.ChallengeType = domain.CertificateChallengeDNS01
	item.DNSProviderID = &provider.ID
	name := normalizeDomain(base.Name)
	switch {
	case host == name || host == "*."+name || domain.WildcardForHost(host) == "*."+name:
		host = "*." + name
	case !domain.IsWildcardHost(host):
		return item
	}
	item.Type = domain.CertificateTypeWildcard
	item.PrimaryDomain = host
	item.SANs = []domain.CertificateSAN{{DomainName: strings.TrimPrefix(host, "*.")}}
	return item
}

// ProviderFor returns the DNS provider that manages a domain: the one chosen for
// it, one that lists it, or the only one there is while nobody knows its list.
func (m *Manager) ProviderFor(ctx context.Context, base domain.Domain) (*domain.DNSProvider, error) {
	all, err := m.dnsProviders.List(ctx)
	if err != nil {
		return nil, err
	}
	if base.DNSProviderID != nil {
		for i := range all {
			if all[i].ID == *base.DNSProviderID && all[i].IsActive {
				return &all[i], nil
			}
		}
		return nil, nil
	}
	usable := slices.DeleteFunc(all, func(item domain.DNSProvider) bool {
		return !item.IsActive || item.LastTestStatus == domain.DNSTestFailed
	})
	best, zone := -1, ""
	for i := range usable {
		if found := dnsprovider.ZoneFor(base.Name, usable[i].Zones); len(found) > len(zone) {
			best, zone = i, found
		}
	}
	if best >= 0 {
		return &usable[best], nil
	}
	if len(usable) == 1 && len(usable[0].Zones) == 0 && dnsprovider.CouldHold(usable[0].Type, base.Name) {
		return &usable[0], nil
	}
	return nil, nil
}
