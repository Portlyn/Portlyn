// Package providertest is a sign-in provider that lets everybody in at once.
package providertest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	ClientID     = "portlyn"
	ClientSecret = "client-secret"
)

// Provider answers with the claims of the moment. It speaks OpenID Connect and,
// below the same address, what GitHub uses.
type Provider struct {
	*httptest.Server
	Claims   map[string]any
	UserInfo map[string]any
	// Trailing makes the provider write its own address with a slash at the end.
	Trailing bool
	// Scopes is what the last visitor was asked for.
	Scopes string

	// GitHub answers by path.
	GitHub map[string]any

	key     *rsa.PrivateKey
	pending url.Values
}

func New(t *testing.T) *Provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &Provider{key: key, Claims: map[string]any{"sub": "lena", "email": "lena@example.com", "email_verified": true, "name": "Lena"}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /keys", p.keys)
	mux.HandleFunc("GET /authorize", p.authorize)
	mux.HandleFunc("GET /login/oauth/authorize", p.authorize)
	mux.HandleFunc("POST /token", p.token)
	mux.HandleFunc("POST /login/oauth/access_token", p.token)
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, p.UserInfo) })
	mux.HandleFunc("GET /api/v3/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-OAuth-Scopes", p.Scopes)
		answer(w, http.StatusOK, p.GitHub[r.URL.Path[len("/api/v3"):]])
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

// Visit does what a browser does at the provider and returns what comes back.
func (p *Provider) Visit(t *testing.T, address string) (code, state string) {
	t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	target, err := resp.Location()
	if err != nil {
		t.Fatalf("the provider did not send the visitor back: %s", resp.Status)
	}
	return target.Query().Get("code"), target.Query().Get("state")
}

// HTTPClient reaches the provider, which the real client refuses on this machine.
func HTTPClient(bool) *http.Client { return &http.Client{Timeout: 5 * time.Second} }

func (p *Provider) issuer() string {
	if p.Trailing {
		return p.URL + "/"
	}
	return p.URL
}

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	document := map[string]any{
		"issuer": p.issuer(), "authorization_endpoint": p.URL + "/authorize", "token_endpoint": p.URL + "/token", "jwks_uri": p.URL + "/keys",
		"end_session_endpoint": p.URL + "/logout", "scopes_supported": []string{"openid", "profile", "email", "groups"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
	}
	if p.UserInfo != nil {
		document["userinfo_endpoint"] = p.URL + "/userinfo"
	}
	answer(w, http.StatusOK, document)
}

func (p *Provider) keys(w http.ResponseWriter, _ *http.Request) {
	encode := base64.RawURLEncoding.EncodeToString
	answer(w, http.StatusOK, map[string]any{"keys": []any{map[string]any{
		"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "test",
		"n": encode(p.key.N.Bytes()), "e": encode(big.NewInt(int64(p.key.E)).Bytes()),
	}}})
}

func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	p.pending = r.URL.Query()
	p.Scopes = p.pending.Get("scope")
	back := p.pending.Get("redirect_uri") + "?" + url.Values{"code": {"code-" + p.pending.Get("code_challenge")}, "state": {p.pending.Get("state")}}.Encode()
	http.Redirect(w, r, back, http.StatusFound)
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.FormValue("client_id"), r.FormValue("client_secret")
	}
	if id != ClientID || secret != ClientSecret {
		answer(w, http.StatusUnauthorized, map[string]any{"error": "invalid_client"})
		return
	}
	sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
	if r.FormValue("code") != "code-"+base64.RawURLEncoding.EncodeToString(sum[:]) || r.FormValue("redirect_uri") != p.pending.Get("redirect_uri") {
		answer(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant"})
		return
	}
	claims := jwt.MapClaims{"iss": p.issuer(), "aud": ClientID, "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(), "nonce": p.pending.Get("nonce")}
	for name, value := range p.Claims {
		claims[name] = value
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = "test"
	signed, err := token.SignedString(p.key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	answer(w, http.StatusOK, map[string]any{"access_token": "opaque", "token_type": "Bearer", "id_token": signed})
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
