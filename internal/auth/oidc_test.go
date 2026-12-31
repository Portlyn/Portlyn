package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"reflect"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
)

func TestClaimValuesFindListsInEveryShape(t *testing.T) {
	claims := map[string]any{
		"groups":                            []any{"family", 7, "admins"},
		"realm_access":                      map[string]any{"roles": []any{"viewer"}},
		"https://example.com/roles":         []any{"editor"},
		"urn:zitadel:iam:org:project:roles": map[string]any{"owner": map[string]any{"1": "x"}, "guest": map[string]any{"1": "x"}},
		"role":                              "admin",
		"address":                           map[string]any{"street": "Main"},
	}
	for path, want := range map[string][]string{
		"groups":                            {"family", "admins"},
		"realm_access.roles":                {"viewer"},
		"https://example.com/roles":         {"editor"},
		"urn:zitadel:iam:org:project:roles": {"guest", "owner"},
		"role":                              {"admin"},
		"address":                           nil,
		"missing.path":                      nil,
		"":                                  nil,
	} {
		if got := claimValues(claims, path); !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %v, want %v", path, got, want)
		}
	}
	lists := (&Identity{Claims: claims}).lists()
	for _, path := range []string{"groups", "realm_access.roles", "role"} {
		if len(lists[path]) == 0 {
			t.Errorf("%s is not offered: %v", path, lists)
		}
	}
	if _, found := lists["address"]; found {
		t.Errorf("an address is offered as a list of groups: %v", lists)
	}
}

func TestVerifiedStaysWithItsAddress(t *testing.T) {
	claims := map[string]any{"sub": "1", "email": "boss@example.com"}
	mergeUserInfo(claims, map[string]any{"email": "me@example.com", "email_verified": true, "groups": []any{"a"}})
	if claims["email"] != "boss@example.com" || boolValue(claims["email_verified"]) || claims["groups"] == nil {
		t.Fatalf("merged %v", claims)
	}
}

func TestSanitizeNextRejectsExternalTargets(t *testing.T) {
	tests := map[string]string{
		"":                          "/services",
		"/audit-logs":               "/audit-logs",
		"https://evil.example/test": "/services",
		"//evil.example/test":       "/services",
		"relative/path":             "/services",
		"/\\evil.example":           "/services",
		"/x\\y":                     "/services",
		"/\t/evil.example":          "/services",
		"/\n/evil.example":          "/services",
		"/ /evil.example":           "/services",
		"/services?tab=1#top":       "/services?tab=1#top",
	}

	for input, want := range tests {
		if got := sanitizeNext(input); got != want {
			t.Fatalf("sanitizeNext(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestOIDCAccessTokenClaimsRequireVerifiedTokenForSameUser(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	issuer := "https://auth.example.com/realms/lab"
	client := &providerClient{
		clientID:    "portlyn",
		jwtVerifier: oidc.NewVerifier(issuer, &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}, &oidc.Config{SkipClientIDCheck: true}),
	}
	sign := func(signer *rsa.PrivateKey, claims jwt.MapClaims) string {
		base := jwt.MapClaims{"iss": issuer, "sub": "user-1", "azp": "portlyn", "aud": []string{"account"}, "exp": time.Now().Add(time.Minute).Unix(), "realm_access": map[string]any{"roles": []string{"portlyn-admin"}}}
		for k, v := range claims {
			base[k] = v
		}
		raw, err := jwt.NewWithClaims(jwt.SigningMethodRS256, base).SignedString(signer)
		if err != nil {
			t.Fatalf("sign token: %v", err)
		}
		return raw
	}

	claims := client.accessTokenClaims(context.Background(), sign(key, nil), "user-1")
	if (&Identity{AccessClaims: claims}).valuesFor("realm_access.roles")[0] != "portlyn-admin" {
		t.Fatal("expected admin role from the access token to be recognized")
	}

	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	rejected := map[string]string{
		"foreign signature": sign(other, nil),
		"other subject":     sign(key, jwt.MapClaims{"sub": "user-2"}),
		"other client":      sign(key, jwt.MapClaims{"azp": "someone-else"}),
		"opaque token":      "opaque-access-token",
	}
	for name, raw := range rejected {
		if claims := client.accessTokenClaims(context.Background(), raw, "user-1"); claims != nil {
			t.Fatalf("%s: expected access token claims to be ignored", name)
		}
	}
}
