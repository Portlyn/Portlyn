package auth

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// StartSignIn returns the address of the provider. Without a provider it takes
// the first one.
func (s *Service) StartSignIn(w http.ResponseWriter, r *http.Request, providerID uint, next string, secure bool) (string, error) {
	providers, err := s.enabledProviders(r.Context())
	if err != nil {
		return "", err
	}
	index := slices.IndexFunc(providers, func(p domain.SignInProvider) bool { return providerID == 0 || p.ID == providerID })
	if index < 0 {
		return "", ErrOIDCDisabled
	}
	return s.startAt(w, r, &providers[index], stateClaims{Purpose: purposeSignIn, Next: sanitizeNext(next)}, secure)
}

// StartTest works for providers that are not switched on yet.
func (s *Service) StartTest(w http.ResponseWriter, r *http.Request, p *domain.SignInProvider, userID uint, secure bool) (string, error) {
	return s.startAt(w, r, p, stateClaims{Purpose: purposeTest, UserID: userID}, secure)
}

func (s *Service) StartConnect(w http.ResponseWriter, r *http.Request, p *domain.SignInProvider, userID uint, secure bool) (string, error) {
	if !p.Enabled {
		return "", ErrOIDCDisabled
	}
	return s.startAt(w, r, p, stateClaims{Purpose: purposeConnect, UserID: userID}, secure)
}

func (s *Service) startAt(w http.ResponseWriter, r *http.Request, p *domain.SignInProvider, claims stateClaims, secure bool) (string, error) {
	client, err := s.clientFor(r.Context(), p)
	if err != nil {
		return "", explainProviderError(err)
	}
	browser, err := rememberBrowser(w, r, secure)
	if err != nil {
		return "", err
	}
	claims.ProviderID = p.ID
	return client.startURL(claims, browser)
}

// ProviderAnswer is the result of coming back from a provider. Only one of
// Login, Test and Connected is set.
type ProviderAnswer struct {
	Provider  *domain.SignInProvider
	Next      string
	Email     string
	UserID    *uint
	Login     *LoginResult
	Test      *SignInTest
	Connected bool
	// Invitation is what the new account Invited came from.
	Invitation *domain.Invitation
	Invited    *domain.User
}

func (s *Service) FinishSignIn(r *http.Request, code, state string, meta RequestMetadata, secure bool) (*ProviderAnswer, error) {
	ctx := r.Context()
	answer := &ProviderAnswer{}
	claims, err := parseState(state, oidcBrowser(r, secure), s.oidcStateSecret)
	if err != nil {
		return answer, err
	}
	answer.Next = claims.Next
	provider, err := s.SignInProviderByID(ctx, claims.ProviderID)
	if err != nil {
		return answer, ErrOIDCDisabled
	}
	answer.Provider = provider
	if !provider.Enabled && claims.Purpose != purposeTest {
		return answer, ErrOIDCDisabled
	}
	if claims.Purpose == purposeTest || claims.Purpose == purposeConnect {
		if err := s.startedBy(r, claims); err != nil {
			return answer, err
		}
		answer.UserID = &claims.UserID
	}
	client, err := s.clientFor(ctx, provider)
	if err != nil {
		return answer, explainProviderError(err)
	}
	who, err := client.exchange(ctx, code, claims.Nonce)
	if err != nil {
		if claims.Purpose == purposeTest {
			s.rememberTest(ctx, provider, "failed", nil)
		}
		return answer, explainProviderError(err)
	}
	answer.Email = who.Email

	switch claims.Purpose {
	case purposeTest:
		answer.Test, err = s.testOf(ctx, provider, who)
	case purposeConnect:
		err = s.connect(ctx, provider, who, claims.UserID)
		answer.Connected = err == nil
	default:
		meta.ProviderID = &provider.ID
		answer.Login, err = s.signInAs(ctx, provider, who, meta, answer)
		if err == nil {
			answer.UserID = &answer.Login.User.ID
		}
	}
	return answer, err
}

func (s *Service) startedBy(r *http.Request, claims *stateClaims) error {
	user, _, session, err := s.AuthenticateRequest(r.Context(), r)
	if err != nil || session == nil || user.ID != claims.UserID {
		return ErrOIDCStateRejected
	}
	if claims.Purpose == purposeTest && user.Role != domain.RoleAdmin {
		return ErrOIDCStateRejected
	}
	return nil
}

func (s *Service) signInAs(ctx context.Context, p *domain.SignInProvider, who *Identity, meta RequestMetadata, answer *ProviderAnswer) (*LoginResult, error) {
	plan, err := s.planSignIn(ctx, p, who)
	if err != nil {
		return nil, err
	}
	if err := s.carryOut(ctx, plan, who); err != nil {
		return nil, err
	}
	if plan.invited != nil {
		answer.Invitation, answer.Invited = plan.invited, plan.user
	}
	if plan.user.AwaitingApproval {
		return nil, ErrAwaitingApproval
	}
	return s.completePrimaryLogin(ctx, plan.user, meta)
}

func (s *Service) connect(ctx context.Context, p *domain.SignInProvider, who *Identity, userID uint) error {
	if who.Subject == "" {
		return ErrOIDCLinkDenied
	}
	known, err := s.signInProviders.IdentityBySubject(ctx, p.ID, who.Subject)
	if err == nil {
		if known.UserID != userID {
			return ErrIdentityTaken
		}
		return nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if _, err := s.signInProviders.IdentityOfUser(ctx, p.ID, userID); !errors.Is(err, store.ErrNotFound) {
		return errors.Join(ErrIdentityTaken, err)
	}
	return s.signInProviders.Connect(ctx, &domain.UserIdentity{UserID: userID, ProviderID: p.ID, Subject: who.Subject, Email: who.Email})
}

// Disconnect refuses to take away the only way into an account.
func (s *Service) Disconnect(ctx context.Context, user *domain.User, providerID uint, hasPasskey bool) error {
	current, err := s.users.GetByID(ctx, user.ID)
	if err != nil {
		return err
	}
	if (current.PasswordHash == "" && !hasPasskey) || s.localLoginDisabled(ctx) {
		another, err := s.SignsInThroughAnother(ctx, user.ID, providerID)
		if err != nil {
			return err
		}
		if !another {
			return ErrLastSignIn
		}
	}
	err = s.signInProviders.Disconnect(ctx, providerID, user.ID)
	s.InvalidateUser(user.ID)
	return err
}

// ProviderSignOut is where the session at the provider can be ended as well.
type ProviderSignOut struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func (s *Service) SignOutAtProvider(ctx context.Context, accessToken, refreshToken string) *ProviderSignOut {
	if s.sessions == nil || s.signInProviders == nil {
		return nil
	}
	var session *domain.Session
	if claims, err := s.ParseToken(accessToken); err == nil {
		session, _ = s.sessions.GetByID(ctx, claims.SessionID)
	}
	if session == nil && refreshToken != "" {
		session, _ = s.sessions.GetByRefreshHash(ctx, hashToken(refreshToken))
	}
	if session == nil || session.ProviderID == nil {
		return nil
	}
	p, err := s.signInProviders.GetByID(ctx, *session.ProviderID)
	if err != nil {
		return nil
	}
	target, err := url.Parse(p.EndSessionURL)
	if err != nil || (target.Scheme != "https" && target.Scheme != "http") || target.Host == "" {
		return nil
	}
	query := target.Query()
	query.Set("client_id", p.ClientID)
	target.RawQuery = query.Encode()
	return &ProviderSignOut{Name: p.Name, URL: target.String()}
}

func (s *Service) rememberTest(ctx context.Context, p *domain.SignInProvider, result string, seen domain.ClaimValues) {
	columns := map[string]any{"last_tested_at": time.Now().UTC(), "last_test_result": result}
	if seen != nil {
		// Groups of an earlier test with another account stay available.
		merged := maps.Clone(p.SeenValues)
		if merged == nil {
			merged = domain.ClaimValues{}
		}
		for path, values := range seen {
			all := append(slices.Clone(merged[path]), values...)
			slices.Sort(all)
			all = slices.Compact(all)
			merged[path] = all[:min(len(all), maxSeenValues)]
		}
		columns["seen_values"] = merged
	}
	_ = s.signInProviders.UpdateColumns(ctx, p.ID, columns)
}
