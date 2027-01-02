package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"portlyn/internal/domain"
	"portlyn/internal/netguard"
)

// providerClient speaks the protocol of one provider. Who may sign in and with
// which rights is decided elsewhere, from the settings of that moment.
type providerClient struct {
	kind        string
	clientID    string
	groupsClaim string
	oauth       oauth2.Config
	verifier    *oidc.IDTokenVerifier
	jwtVerifier *oidc.IDTokenVerifier
	provider    *oidc.Provider
	endSession  string
	stateSecret []byte
	http        *http.Client
	githubAPI   string
}

// Identity is what a provider says about somebody.
type Identity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Username      string
	Claims        map[string]any
	AccessClaims  map[string]any
}

func providerHTTPClient(allowPrivate bool) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{
		Timeout: 10 * time.Second,
		Control: netguard.DialControl(allowPrivate),
	}).DialContext
	return &http.Client{Transport: transport, Timeout: 15 * time.Second}
}

func newProviderClient(p *domain.SignInProvider, redirectURL string, client *http.Client, stateSecret []byte) (*providerClient, error) {
	c := &providerClient{
		kind:        p.Kind,
		clientID:    p.ClientID,
		groupsClaim: p.GroupsClaim,
		oauth:       oauth2.Config{ClientID: p.ClientID, ClientSecret: p.ClientSecret, RedirectURL: redirectURL},
		stateSecret: stateSecret,
		http:        client,
	}
	if p.Kind == domain.ProviderKindGitHub {
		c.setGitHubEndpoints(p.IssuerURL)
		return c, nil
	}
	provider, err := oidc.NewProvider(oidc.ClientContext(context.Background(), client), p.IssuerURL)
	if err != nil {
		return nil, fmt.Errorf("read discovery document: %w", err)
	}
	var document struct {
		EndSession string   `json:"end_session_endpoint"`
		Scopes     []string `json:"scopes_supported"`
	}
	if err := provider.Claims(&document); err != nil {
		return nil, fmt.Errorf("read discovery document: %w", err)
	}
	c.provider = provider
	c.endSession = document.EndSession
	c.oauth.Endpoint = provider.Endpoint()
	c.oauth.Scopes = []string{oidc.ScopeOpenID, "profile", "email"}
	if asksForGroups(p, document.Scopes) {
		c.oauth.Scopes = append(c.oauth.Scopes, "groups")
	}
	c.verifier = provider.Verifier(&oidc.Config{ClientID: p.ClientID})
	c.jwtVerifier = provider.Verifier(&oidc.Config{SkipClientIDCheck: true})
	return c, nil
}

// asksForGroups leaves out providers that announce the scope but refuse clients
// it was not assigned to.
func asksForGroups(p *domain.SignInProvider, supported []string) bool {
	switch p.Kind {
	case domain.ProviderKindKeycloak, domain.ProviderKindAuthentik:
		return false
	}
	return p.GroupsClaim == "groups" && slices.Contains(supported, "groups")
}

func (c *providerClient) startURL(claims stateClaims, browser string) (string, error) {
	nonce, err := randomCode(8)
	if err != nil {
		return "", err
	}
	claims.Nonce = nonce
	state, err := signState(claims, browser, c.stateSecret)
	if err != nil {
		return "", err
	}
	oauth := c.oauth
	options := []oauth2.AuthCodeOption{
		oauth2.SetAuthURLParam("code_challenge", pkceChallenge(c.pkceVerifier(nonce))),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"),
	}
	if c.kind == domain.ProviderKindGitHub {
		oauth.Scopes = c.githubScopes(claims.Purpose == purposeTest)
	} else {
		options = append(options, oidc.Nonce(nonce))
	}
	return oauth.AuthCodeURL(state, options...), nil
}

func (c *providerClient) pkceVerifier(nonce string) string {
	mac := hmac.New(sha256.New, c.stateSecret)
	_, _ = mac.Write([]byte("pkce:" + nonce))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *providerClient) exchange(ctx context.Context, code, nonce string) (*Identity, error) {
	ctx = oidc.ClientContext(ctx, c.http)
	token, err := c.oauth.Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", c.pkceVerifier(nonce)))
	if err != nil {
		return nil, fmt.Errorf("exchange code: %w", err)
	}
	if c.kind == domain.ProviderKindGitHub {
		return c.githubIdentity(ctx, token.AccessToken)
	}

	rawIDToken, _ := token.Extra("id_token").(string)
	if strings.TrimSpace(rawIDToken) == "" {
		return nil, errNoIDToken
	}
	idToken, err := c.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return nil, fmt.Errorf("verify id token: %w", err)
	}
	if idToken.Nonce != nonce {
		return nil, ErrInvalidToken
	}
	var claims map[string]any
	if err := idToken.Claims(&claims); err != nil {
		return nil, fmt.Errorf("decode claims: %w", err)
	}
	if err := c.addUserInfo(ctx, token, claims); err != nil {
		return nil, err
	}
	identity := &Identity{
		Subject:       idToken.Subject,
		Email:         strings.ToLower(strings.TrimSpace(stringValue(claims["email"]))),
		EmailVerified: boolValue(claims["email_verified"]),
		Name:          firstNonEmpty(stringValue(claims["name"]), stringValue(claims["given_name"])),
		Username:      firstNonEmpty(stringValue(claims["preferred_username"]), stringValue(claims["nickname"])),
		Claims:        claims,
		AccessClaims:  c.accessTokenClaims(ctx, token.AccessToken, idToken.Subject),
	}
	if c.kind == domain.ProviderKindMicrosoft {
		identity.EmailVerified = identity.EmailVerified || boolValue(claims["xms_edov"])
	}
	return identity, nil
}

// addUserInfo asks for what the ID token leaves out. Some providers keep the
// address and the groups there.
func (c *providerClient) addUserInfo(ctx context.Context, token *oauth2.Token, claims map[string]any) error {
	if c.kind == domain.ProviderKindMicrosoft {
		return nil
	}
	groupsMissing := c.groupsClaim != "" && len(claimValues(claims, c.groupsClaim)) == 0
	if c.provider == nil || c.provider.UserInfoEndpoint() == "" || (stringValue(claims["email"]) != "" && claims["email_verified"] != nil && !groupsMissing) {
		return nil
	}
	info, err := c.provider.UserInfo(ctx, oauth2.StaticTokenSource(token))
	if err != nil {
		slog.Warn("user info of the sign-in provider could not be read", "error", err)
		return nil
	}
	if info.Subject != stringValue(claims["sub"]) {
		return errors.New("user info belongs to somebody else")
	}
	var extra map[string]any
	if err := info.Claims(&extra); err != nil {
		return fmt.Errorf("decode user info: %w", err)
	}
	mergeUserInfo(claims, extra)
	return nil
}

func mergeUserInfo(claims, extra map[string]any) {
	// Verified belongs to the address it came with.
	if email := stringValue(claims["email"]); email != "" && !strings.EqualFold(email, stringValue(extra["email"])) {
		delete(extra, "email_verified")
	} else if email == "" {
		delete(claims, "email_verified")
	}
	for name, value := range extra {
		if _, known := claims[name]; !known {
			claims[name] = value
		}
	}
}

func (c *providerClient) accessTokenClaims(ctx context.Context, raw, subject string) map[string]any {
	if c.jwtVerifier == nil || strings.Count(raw, ".") != 2 || subject == "" {
		return nil
	}
	parsed, err := c.jwtVerifier.Verify(ctx, raw)
	if err != nil || parsed.Subject != subject {
		return nil
	}
	var claims map[string]any
	if err := parsed.Claims(&claims); err != nil {
		return nil
	}
	if stringValue(claims["azp"]) != c.clientID && !slices.Contains(parsed.Audience, c.clientID) {
		return nil
	}
	return claims
}
