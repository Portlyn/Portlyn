package acme

import (
	"context"
	"net/netip"
	"strings"

	"portlyn/internal/dnscheck"
	"portlyn/internal/domain"
)

// prepare finds the usual mistakes before the certificate authority counts them.
func (m *Manager) prepare(ctx context.Context, item *domain.Certificate, names []string) error {
	if item.ChallengeType == domain.CertificateChallengeDNS01 {
		return m.checkProvider(ctx, item)
	}
	if m.ownAuthority(item) {
		return nil
	}
	m.names.Forget(names...)
	for _, name := range names {
		m.setStep(ctx, item, domain.CertificateStepName)
		status := m.names.Check(ctx, name)
		if err := m.checkName(ctx, name, status); err != nil {
			return err
		}
		m.setStep(ctx, item, domain.CertificateStepReach)
		if m.names.Reach(ctx, status) {
			continue
		}
		if status.State == dnscheck.StateCloudflare {
			return localFailure(domain.CertificateFailureNotReachable, "%s runs through Cloudflare, but its requests do not arrive here", name)
		}
		// Many routers do not let a server reach itself over its own public
		// address, so this proves nothing. After a refusal the authority is asked
		// in growing intervals, and at once when the request comes through.
		if item.FailureCode == domain.CertificateFailureNotReachable && !timeToAskAgain(item.FailureCount) {
			return &Failure{Code: item.FailureCode, Message: item.LastError, Local: true}
		}
	}
	return nil
}

// With one look every five minutes this doubles the distance up to a day.
func timeToAskAgain(failures int) bool {
	return failures&(failures-1) == 0 || failures%int(retryMaxDelay/retryBaseDelay) == 0
}

func (m *Manager) checkProvider(ctx context.Context, item *domain.Certificate) error {
	if item.DNSProviderID == nil || *item.DNSProviderID == 0 {
		return localFailure(domain.CertificateFailureProviderMissing, "%s needs a DNS provider", firstCertificateName(item))
	}
	provider, err := m.dnsProviders.GetByID(ctx, *item.DNSProviderID)
	if err != nil {
		return err
	}
	if !provider.IsActive {
		return localFailure(domain.CertificateFailureProviderMissing, "The DNS provider %s is paused", provider.Name)
	}
	return nil
}

func (m *Manager) checkName(ctx context.Context, name string, status dnscheck.Status) error {
	switch status.State {
	case dnscheck.StateHere, dnscheck.StateCloudflare:
		return nil
	case dnscheck.StateMissing:
		return localFailure(domain.CertificateFailureNoRecord, "There is no DNS record for %s", name)
	case dnscheck.StatePrivate:
		return localFailure(domain.CertificateFailurePrivateAddress, "%s points to %s, which only exists in your own network", name, join(status.Addresses))
	case dnscheck.StateElsewhere:
		public, _ := m.names.Public(ctx)
		if len(public) == 0 {
			return localFailure(domain.CertificateFailureAddressUnknown, "%s points to %s. Is that this server?", name, join(status.Addresses))
		}
		return localFailure(domain.CertificateFailurePointsElsewhere, "%s points to %s, this server is %s", name, join(status.Addresses), join(public))
	default:
		return localFailure(domain.CertificateFailureOther, "The DNS record of %s could not be read, no name server answers", name)
	}
}

// ownAuthority is true with an authority inside the own network. It sees other
// names and addresses than the internet does.
func (m *Manager) ownAuthority(item *domain.Certificate) bool {
	return strings.TrimSpace(m.cfg.ACMECAURL) != "" && item.Issuer != domain.CertificateIssuerLetsEncryptStaging
}

// Certifiable tells whether a certificate for the host can be requested at all.
func (m *Manager) Certifiable(host string) bool {
	if domain.PublicHost(host) {
		return true
	}
	if strings.TrimSpace(m.cfg.ACMECAURL) == "" {
		return false
	}
	host = strings.TrimPrefix(normalizeDomain(host), "*.")
	_, err := netip.ParseAddr(host)
	return err != nil && strings.Contains(host, ".") && !strings.HasSuffix(host, ".localhost")
}

func join(addresses []netip.Addr) string {
	out := make([]string, 0, len(addresses))
	for _, address := range addresses {
		out = append(out, address.String())
	}
	return strings.Join(out, " and ")
}
