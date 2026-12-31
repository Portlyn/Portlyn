package proxy

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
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
