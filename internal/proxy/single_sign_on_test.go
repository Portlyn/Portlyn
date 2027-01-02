package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func TestOnlyTheChosenProviderOpensAService(t *testing.T) {
	route := protectedRoute(echo(t))
	route.EffectiveMethod, route.EffectiveMethodConfig = domain.AccessMethodOIDCOnly, domain.JSONObject{"provider_ids": []any{float64(2)}}
	gate := newGate(t, ManagerOptions{}, route)
	user := &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderOIDC}
	if err := gate.users.Create(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	chosen, other := uint(2), uint(3)
	for name, tt := range map[string]struct {
		provider *uint
		want     int
	}{
		"password":        {nil, http.StatusUnauthorized},
		"other provider":  {&other, http.StatusUnauthorized},
		"chosen provider": {&chosen, http.StatusOK},
	} {
		login, err := gate.auth.CompletePasskeyLogin(context.Background(), user.ID, auth.RequestMetadata{ProviderID: tt.provider})
		if err != nil {
			t.Fatal(err)
		}
		token, err := gate.auth.IssueSessionBridgeToken(login.User, login.Session, "wiki.other.test")
		if err != nil {
			t.Fatal(err)
		}
		query := url.Values{"token": {token}, "returnTo": {"https://wiki.other.test/"}}
		cookie := hostCookie(t, gate.serve(http.MethodGet, "https://wiki.other.test/_portlyn/session-bridge?"+query.Encode(), nil))
		if rec := gate.serve(http.MethodGet, "https://wiki.other.test/api", nil, cookie); rec.Code != tt.want {
			t.Errorf("%s: got %d, want %d", name, rec.Code, tt.want)
		}
	}
}

func TestAPITokensDoNotCountAsSingleSignOn(t *testing.T) {
	ctx := context.Background()
	route := protectedRoute(echo(t))
	route.EffectiveMethod = domain.AccessMethodOIDCOnly
	gate := newGate(t, ManagerOptions{}, route)
	providers, tokens := store.NewSignInProviderStore(gate.db, nil), store.NewAPITokenStore(gate.db)
	gate.auth.SetSignInProviderStore(providers)
	gate.auth.SetAPITokenStore(tokens)
	owner := &domain.User{Email: "lena@example.com", Role: domain.RoleAdmin, Active: true}
	provider := &domain.SignInProvider{Name: "Home", Kind: domain.ProviderKindOther, Enabled: true}
	if err := errors.Join(gate.users.Create(ctx, owner), providers.Save(ctx, provider)); err != nil {
		t.Fatal(err)
	}
	if err := providers.Connect(ctx, &domain.UserIdentity{UserID: owner.ID, ProviderID: provider.ID, Subject: "lena"}); err != nil {
		t.Fatal(err)
	}
	raw, prefix, hash, err := auth.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Create(ctx, &domain.APIToken{Name: "script", Prefix: prefix, TokenHash: hash, Role: domain.RoleAdmin, CreatedByID: &owner.ID}); err != nil {
		t.Fatal(err)
	}
	if rec := gate.serve(http.MethodGet, "https://wiki.other.test/api", http.Header{"Authorization": {"Bearer " + raw}}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}
