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
// asks how the session began, an API token has none and stands for its owner.
func (s *Service) SingleSignOnAccepted(ctx context.Context, user *domain.User, session *domain.Session, config domain.JSONObject) bool {
	if user == nil || !user.Active {
		return false
	}
	if session != nil {
		return session.ProviderID != nil && domain.ProviderAccepted(config, *session.ProviderID)
	}
	return domain.ProviderAccepted(config, s.ConnectedProviders(ctx, user.ID)...)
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
		return nil, err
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
