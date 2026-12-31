package http

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"portlyn/internal/domain"
)

// validateAndHydrateCertificate checks a certificate and chooses what was left
// open: the domain, the kind and the way the names are proven.
func (s *Server) validateAndHydrateCertificate(ctx context.Context, item *domain.Certificate) error {
	if item.DomainID == 0 {
		if len(certificateDomainNames(item)) == 0 {
			return errors.New("enter at least one name")
		}
		domains, err := s.domains.List(ctx)
		if err != nil {
			return err
		}
		for _, name := range certificateDomainNames(item) {
			if base := domain.DomainOf(name, domains); base != nil {
				item.DomainID = base.ID
				break
			}
		}
		if item.DomainID == 0 {
			return fmt.Errorf("no domain here matches %s. Add the domain first", strings.Join(certificateDomainNames(item), ", "))
		}
	}
	base, err := s.domains.GetByID(ctx, item.DomainID)
	if err != nil {
		return err
	}
	item.Domain = *base
	if item.PrimaryDomain == "" {
		item.PrimaryDomain = base.Name
	}
	item.PrimaryDomain = normalizeHostname(item.PrimaryDomain)

	if item.Type == domain.CertificateTypeWildcard && !strings.HasPrefix(item.PrimaryDomain, "*.") {
		base := item.PrimaryDomain
		item.PrimaryDomain = "*." + base
		sans := []domain.CertificateSAN{{DomainName: base}}
		for _, san := range item.SANs {
			if name := normalizeHostname(san.DomainName); name != base && name != item.PrimaryDomain {
				sans = append(sans, san)
			}
		}
		item.SANs = sans
	}

	names, err := normalizeCertificateNames(item.PrimaryDomain, item.SANs)
	if err != nil {
		return err
	}
	if s.acme != nil && !s.acme.Certifiable(names[0]) {
		return fmt.Errorf("no public certificate exists for %s, the name is only valid inside your network", names[0])
	}
	item.PrimaryDomain = names[0]
	item.SANs = toCertificateSANs(names[1:])
	wildcard := slices.ContainsFunc(names, domain.IsWildcardHost)

	switch {
	case item.Type == "" && wildcard:
		item.Type = domain.CertificateTypeWildcard
	case item.Type == "" && len(names) > 1:
		item.Type = domain.CertificateTypeMultiSAN
	case item.Type == "":
		item.Type = domain.CertificateTypeSingle
	}
	if item.Type != domain.CertificateTypeWildcard && domain.IsWildcardHost(item.PrimaryDomain) {
		return fmt.Errorf("wildcard primary domains require certificate type wildcard")
	}
	if err := s.chooseValidation(ctx, item, wildcard); err != nil {
		return err
	}
	if item.RenewalWindowDays == 0 {
		item.RenewalWindowDays = 30
	}
	if item.Issuer == "" {
		item.Issuer = domain.CertificateIssuerLetsEncryptProd
	}
	if item.Status == "" {
		item.Status = domain.CertificateStatusPending
	}
	return nil
}

func (s *Server) chooseValidation(ctx context.Context, item *domain.Certificate, wildcard bool) error {
	if item.ChallengeType == "" {
		item.ChallengeType = domain.CertificateChallengeHTTP01
		if item.DNSProviderID != nil {
			item.ChallengeType = domain.CertificateChallengeDNS01
		} else if s.acme != nil {
			provider, err := s.acme.ProviderFor(ctx, item.Domain)
			if err != nil {
				return err
			}
			if provider != nil {
				item.ChallengeType, item.DNSProviderID = domain.CertificateChallengeDNS01, &provider.ID
			}
		}
		if wildcard && item.DNSProviderID == nil {
			return fmt.Errorf("a wildcard certificate needs a DNS provider")
		}
	}
	if item.ChallengeType != domain.CertificateChallengeDNS01 {
		if wildcard {
			return fmt.Errorf("wildcard certificates require dns-01 challenge")
		}
		item.DNSProviderID, item.DNSProvider = nil, nil
		return nil
	}
	if item.DNSProviderID == nil || *item.DNSProviderID == 0 {
		return fmt.Errorf("dns-01 challenge requires an active DNS provider")
	}
	provider, err := s.dnsProviders.GetByID(ctx, *item.DNSProviderID)
	if err != nil {
		return err
	}
	if !provider.IsActive {
		return fmt.Errorf("selected DNS provider is not active")
	}
	item.DNSProvider = sanitizeDNSProvider(s.dataSecrets(), provider)
	return nil
}

func normalizeCertificateNames(primary string, sans []domain.CertificateSAN) ([]string, error) {
	seen := map[string]struct{}{}
	names := make([]string, 0, len(sans)+1)
	for _, candidate := range append([]string{primary}, sanNames(sans)...) {
		name := normalizeHostname(candidate)
		if name == "" {
			continue
		}
		if !isValidCertificateDNSName(name) {
			return nil, fmt.Errorf("invalid certificate domain %q", candidate)
		}
		if _, ok := seen[name]; ok {
			return nil, fmt.Errorf("duplicate certificate domain %q", candidate)
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("at least one valid certificate domain is required")
	}
	return names, nil
}

func toCertificateSANs(names []string) []domain.CertificateSAN {
	items := make([]domain.CertificateSAN, 0, len(names))
	for _, name := range names {
		items = append(items, domain.CertificateSAN{DomainName: name})
	}
	return items
}

func sanNames(items []domain.CertificateSAN) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.DomainName)
	}
	return out
}

func isValidCertificateDNSName(value string) bool {
	if strings.HasPrefix(value, "*.") {
		value = strings.TrimPrefix(value, "*.")
	}
	if value == "" || len(value) > 253 || strings.Contains(value, "..") {
		return false
	}
	labels := strings.Split(value, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 {
			return false
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '-') {
				return false
			}
		}
	}
	return true
}
