package auth

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"portlyn/internal/domain"
	"portlyn/internal/netguard"
)

const (
	googleAddress    = "https://accounts.google.com"
	microsoftAddress = "https://login.microsoftonline.com/"
	discoveryPath    = "/.well-known/openid-configuration"
)

// Microsoft names the directory in the tokens by its ID, whatever was asked for.
var microsoftIssuer = regexp.MustCompile(`^https://login\.microsoftonline\.com/[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}/v2\.0$`)

// ProviderError is a problem that whoever sets up the provider can solve.
type ProviderError struct {
	Code    string
	Message string
	cause   error
}

func (e *ProviderError) Error() string { return e.Message }
func (e *ProviderError) Unwrap() error { return e.cause }

// DefaultProviderAddress is empty for kinds that need an address.
func DefaultProviderAddress(kind string) string {
	switch kind {
	case domain.ProviderKindGoogle:
		return googleAddress
	case domain.ProviderKindGitHub:
		return GitHubAddress
	}
	return ""
}

// CheckProviderAddress does what is possible without asking the provider.
func (s *Service) CheckProviderAddress(p *domain.SignInProvider) error {
	address, err := s.issuerAddress(p)
	if err != nil {
		return err
	}
	p.IssuerURL, p.EndSessionURL = address, ""
	return nil
}

// Discover reads the discovery document and corrects the address to the one the
// provider uses itself.
func (s *Service) Discover(ctx context.Context, p *domain.SignInProvider) error {
	address, err := s.issuerAddress(p)
	if err != nil {
		return err
	}
	p.IssuerURL = address
	if p.Kind == domain.ProviderKindGitHub {
		p.EndSessionURL = ""
		return nil
	}
	document := strings.TrimRight(address, "/") + discoveryPath
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, document, nil)
	if err != nil {
		return &ProviderError{Code: "provider_address_invalid", Message: "the address is not valid", cause: err}
	}
	resp, err := s.providerHTTP(s.allowsPrivate(p)).Do(req)
	if errors.Is(err, netguard.ErrBlocked) && s.allowsPrivate(p) {
		return &ProviderError{Code: "provider_address_invalid", Message: "the provider cannot be at this address", cause: err}
	}
	if err != nil {
		return explainProviderError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var found struct {
		Issuer        string `json:"issuer"`
		Authorization string `json:"authorization_endpoint"`
		Token         string `json:"token_endpoint"`
		EndSession    string `json:"end_session_endpoint"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&found) != nil || found.Authorization == "" || found.Token == "" {
		return &ProviderError{Code: "provider_no_discovery", Message: fmt.Sprintf("there is no sign-in service at %s (status %d)", document, resp.StatusCode)}
	}
	if strings.TrimRight(found.Issuer, "/") != strings.TrimRight(address, "/") {
		return &ProviderError{Code: "provider_other_issuer", Message: "the provider calls itself " + found.Issuer + ", use that address"}
	}
	p.IssuerURL, p.EndSessionURL = found.Issuer, found.EndSession
	return nil
}

func (s *Service) issuerAddress(p *domain.SignInProvider) (string, error) {
	address := strings.TrimSpace(p.IssuerURL)
	switch p.Kind {
	case domain.ProviderKindGoogle:
		return googleAddress, nil
	case domain.ProviderKindGitHub:
		if address == "" {
			return GitHubAddress, nil
		}
	case domain.ProviderKindMicrosoft:
		if !microsoftIssuer.MatchString(address) {
			return "", &ProviderError{Code: "provider_address_invalid", Message: "the directory ID has the form 00000000-0000-0000-0000-000000000000"}
		}
	}
	address = strings.TrimSuffix(strings.TrimSuffix(address, "/"), discoveryPath)
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", &ProviderError{Code: "provider_address_invalid", Message: "the address has to look like https://id.example.com"}
	}
	if parsed.Scheme != "https" && !s.allowInsecureDevMode {
		return "", &ProviderError{Code: "provider_address_invalid", Message: "the address has to start with https"}
	}
	if netguard.IsBlockedHostName(strings.ToLower(parsed.Hostname())) {
		return "", &ProviderError{Code: "provider_address_invalid", Message: "this address is not allowed"}
	}
	return address, nil
}

func explainProviderError(err error) error {
	var (
		known       *ProviderError
		dns         *net.DNSError
		certificate *tls.CertificateVerificationError
		refused     *oauth2.RetrieveError
		expired     *oidc.TokenExpiredError
		network     net.Error
	)
	explain := func(code, message string) error { return &ProviderError{Code: code, Message: message, cause: err} }
	switch {
	case errors.As(err, &known), errors.Is(err, ErrInvalidToken):
		return err
	case errors.Is(err, netguard.ErrBlocked):
		return explain("provider_private_address", "the provider is in a private network, which is not allowed for it")
	case errors.As(err, &dns):
		return explain("provider_unknown_host", "the name "+dns.Name+" was not found")
	case errors.As(err, &certificate):
		return explain("provider_certificate", "the certificate of the provider is not trusted: "+certificate.Err.Error())
	case errors.As(err, &refused):
		switch refused.ErrorCode {
		case "invalid_client", "unauthorized_client", "incorrect_client_credentials":
			return explain("provider_client_refused", "the provider does not accept the client ID or the client secret")
		case "redirect_uri_mismatch":
			return explain("provider_redirect", "the redirect address is not entered at the provider")
		}
		return explain("provider_refused", strings.TrimSpace("the provider refused the sign-in "+refused.ErrorCode))
	case errors.As(err, &expired):
		return explain("provider_clock", "the answer of the provider is expired, compare the clocks of both servers")
	case errors.Is(err, errNoIDToken):
		return explain("provider_no_id_token", "the provider sent no ID token, allow the scope openid for this client")
	case errors.As(err, &network):
		return explain("provider_unreachable", "the provider does not answer")
	}
	return err
}
