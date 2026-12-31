package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func (s *Service) SetSignInProviderStore(providers *store.SignInProviderStore) {
	s.signInProviders = providers
}

func (s *Service) SignInProviders() *store.SignInProviderStore {
	return s.signInProviders
}

// SetProviderHTTPClient replaces the client that keeps providers from pointing
// at this machine. Tests have theirs there.
func (s *Service) SetProviderHTTPClient(client func(allowPrivate bool) *http.Client) {
	s.providerHTTP = client
}

// OfferedProvider is what the sign-in pages may know about a provider.
type OfferedProvider struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// OfferedProviders lists who can be used to sign in. A service that only accepts
// single sign-on passes its settings and gets the ones it accepts.
func (s *Service) OfferedProviders(ctx context.Context, config domain.JSONObject) []OfferedProvider {
	offered := []OfferedProvider{}
	providers, err := s.enabledProviders(ctx)
	if err != nil {
		return offered
	}
	for _, p := range providers {
		if domain.ProviderAccepted(config, p.ID) {
			offered = append(offered, OfferedProvider{ID: p.ID, Name: p.Name, Kind: p.Kind})
		}
	}
	return offered
}

// ProvidersForInvitation lists who can prove that somebody is the invited person.
func (s *Service) ProvidersForInvitation(ctx context.Context, email string) ([]OfferedProvider, error) {
	offered := []OfferedProvider{}
	if email == "" {
		return offered, nil
	}
	providers, err := s.enabledProviders(ctx)
	for _, p := range providers {
		if p.LinkByEmail && !domainRefused(&p, email) {
			offered = append(offered, OfferedProvider{ID: p.ID, Name: p.Name, Kind: p.Kind})
		}
	}
	return offered, err
}

func (s *Service) HasEnabledProvider(ctx context.Context) bool {
	providers, err := s.enabledProviders(ctx)
	return err == nil && len(providers) > 0
}

func (s *Service) enabledProviders(ctx context.Context) ([]domain.SignInProvider, error) {
	if s.signInProviders == nil {
		return nil, nil
	}
	providers, err := s.signInProviders.List(ctx)
	return slices.DeleteFunc(providers, func(p domain.SignInProvider) bool { return !p.Enabled }), err
}

// SingleSignOnAccepted decides for a service that only accepts single sign-on. It
// asks how the session began, so an API token never gets in.
func SingleSignOnAccepted(user *domain.User, session *domain.Session, config domain.JSONObject) bool {
	return user != nil && user.Active && session != nil && session.ProviderID != nil && domain.ProviderAccepted(config, *session.ProviderID)
}

func (s *Service) ConnectedProviders(ctx context.Context, userID uint) []uint {
	if s.signInProviders == nil {
		return nil
	}
	identities, err := s.signInProviders.IdentitiesOfUser(ctx, userID)
	if err != nil {
		return nil
	}
	ids := make([]uint, 0, len(identities))
	for _, identity := range identities {
		ids = append(ids, identity.ProviderID)
	}
	return ids
}

// SignsInThroughAnother tells whether an enabled provider other than the given
// one leads into the account.
func (s *Service) SignsInThroughAnother(ctx context.Context, userID, providerID uint) (bool, error) {
	providers, err := s.enabledProviders(ctx)
	if err != nil {
		return false, err
	}
	connected := s.ConnectedProviders(ctx, userID)
	return slices.ContainsFunc(providers, func(p domain.SignInProvider) bool {
		return p.ID != providerID && slices.Contains(connected, p.ID)
	}), nil
}

// RedirectURL is the address that has to be entered at the provider.
func (s *Service) RedirectURL(ctx context.Context, p *domain.SignInProvider) string {
	if p.RedirectURL != "" {
		return p.RedirectURL
	}
	return s.currentFrontendBaseURL(ctx) + domain.SignInCallbackPath
}

func (s *Service) allowsPrivate(p *domain.SignInProvider) bool {
	return p.AllowPrivateAddress || s.fallbackOIDC.AllowPrivateIssuer
}

type cachedProviderClient struct {
	key    string
	client *providerClient
}

// clientFor builds a new client whenever another hub or an admin changed something.
func (s *Service) clientFor(ctx context.Context, p *domain.SignInProvider) (*providerClient, error) {
	redirectURL := s.RedirectURL(ctx, p)
	raw, err := json.Marshal([]any{p.Kind, p.IssuerURL, p.ClientID, p.ClientSecret, redirectURL, p.GroupsClaim, s.allowsPrivate(p)})
	if err != nil {
		return nil, err
	}
	key := hashToken(string(raw))
	if cached, ok := s.providerClients.Load(p.ID); ok && cached.(cachedProviderClient).key == key {
		return cached.(cachedProviderClient).client, nil
	}
	client, err := newProviderClient(p, redirectURL, s.providerHTTP(s.allowsPrivate(p)), s.oidcStateSecret)
	if err != nil {
		// A setup file can bring an address that nobody compared with the provider yet.
		found := *p
		if s.Discover(ctx, &found) != nil || found.IssuerURL == p.IssuerURL {
			return nil, err
		}
		p.IssuerURL = found.IssuerURL
		if err := s.signInProviders.UpdateColumns(ctx, p.ID, map[string]any{"issuer_url": p.IssuerURL}); err != nil {
			return nil, err
		}
		return s.clientFor(ctx, p)
	}
	s.providerClients.Store(p.ID, cachedProviderClient{key: key, client: client})
	if client.endSession != p.EndSessionURL {
		_ = s.signInProviders.UpdateColumns(ctx, p.ID, map[string]any{"end_session_url": client.endSession})
	}
	return client, nil
}

// SignInProviderByID also finds providers that are switched off, for tests.
func (s *Service) SignInProviderByID(ctx context.Context, id uint) (*domain.SignInProvider, error) {
	if s.signInProviders == nil {
		return nil, store.ErrNotFound
	}
	return s.signInProviders.GetByID(ctx, id)
}

func emailDomain(email string) string {
	if at := strings.LastIndex(email, "@"); at > 0 {
		return strings.ToLower(strings.TrimSpace(email[at+1:]))
	}
	return ""
}
