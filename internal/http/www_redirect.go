package http

import (
	"context"
	"fmt"

	"portlyn/internal/domain"
)

func wwwName(name string) string {
	if name = normalizeHostname(name); name == "" {
		return ""
	}
	return "www." + name
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// redirectedHost is the name that visitors are sent away from.
func redirectedHost(item *domain.Domain) string {
	switch item.WWWRedirect {
	case domain.WWWToBare:
		return wwwName(item.Name)
	case domain.WWWToWWW:
		return normalizeHostname(item.Name)
	}
	return ""
}

// checkWWWRedirect refuses a redirect that would do nothing, because the proxy
// prefers a service at the same address.
func (s *Server) checkWWWRedirect(ctx context.Context, item *domain.Domain) error {
	host := redirectedHost(item)
	if host == "" {
		return nil
	}
	services, err := s.services.List(ctx)
	if err != nil {
		return err
	}
	for _, service := range services {
		if domain.ServiceHost(service) == host {
			return fmt.Errorf("%s has its own service: %s", host, service.Name)
		}
	}
	return nil
}

// useWWWRedirect makes a changed redirect work right away. Browsers only follow
// it over HTTPS with a certificate for the name they came to.
func (s *Server) useWWWRedirect(ctx context.Context, item *domain.Domain) error {
	for _, host := range []string{normalizeHostname(item.Name), wwwName(item.Name)} {
		if err := s.proxy.InvalidateHost(ctx, host); err != nil {
			return err
		}
	}
	host := redirectedHost(item)
	if host == "" || s.acme == nil || !s.acme.ACMEReady() {
		return nil
	}
	existing, err := s.certificates.List(ctx)
	if err != nil || domain.HostCoveredByCertificates(host, existing) {
		return err
	}
	wanted := &domain.Certificate{
		DomainID:          item.ID,
		PrimaryDomain:     host,
		Type:              domain.CertificateTypeSingle,
		Status:            domain.CertificateStatusPending,
		ChallengeType:     domain.CertificateChallengeHTTP01,
		Issuer:            domain.CertificateIssuerLetsEncryptProd,
		RenewalWindowDays: 30,
		IsAutoRenew:       true,
	}
	if provider := s.pickAutoCertProvider(ctx, nil); provider != nil {
		wanted.ChallengeType, wanted.DNSProviderID = domain.CertificateChallengeDNS01, &provider.ID
	}
	return s.certificates.Create(ctx, wanted)
}
