package http

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"portlyn/internal/auth/providertest"
	"portlyn/internal/domain"
)

func providerBody(t *testing.T, changes map[string]any) string {
	t.Helper()
	body := map[string]any{"name": "Home", "kind": "other", "enabled": true, "client_id": providertest.ClientID, "client_secret": providertest.ClientSecret, "newcomers": "everybody"}
	for name, value := range changes {
		body[name] = value
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestSignInProvidersFromTheDashboard(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	provider := providertest.New(t)
	_, admin := addUser(t, server, "root@example.com", domain.RoleAdmin)
	_, viewer := addUser(t, server, "max@example.com", domain.RoleViewer)

	if rec := callAPI(t, server, http.MethodGet, "/api/v1/sign-in-providers", "", viewer.Token); rec.Code != http.StatusForbidden {
		t.Fatalf("a viewer got %d", rec.Code)
	}
	for name, changes := range map[string]map[string]any{
		"no secret":              {"issuer_url": provider.URL, "client_secret": ""},
		"no domains":             {"issuer_url": provider.URL, "newcomers": "domains"},
		"not a domain":           {"issuer_url": provider.URL, "newcomers": "domains", "email_domains": []string{"a b"}},
		"groups without a claim": {"issuer_url": provider.URL, "admin_values": []string{"admins"}},
		"unknown kind":           {"issuer_url": provider.URL, "kind": "myspace"},
	} {
		if rec := callAPI(t, server, http.MethodPost, "/api/v1/sign-in-providers", providerBody(t, changes), admin.Token); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := callAPI(t, server, http.MethodPost, "/api/v1/sign-in-providers", providerBody(t, map[string]any{"issuer_url": provider.URL + "/nope"}), admin.Token); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "provider_no_discovery") {
		t.Fatalf("wrong address: %d %s", rec.Code, rec.Body)
	}

	rec := callAPI(t, server, http.MethodPost, "/api/v1/sign-in-providers", providerBody(t, map[string]any{"issuer_url": provider.URL}), admin.Token)
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), providertest.ClientSecret) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var created signInProviderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/sign-in-providers/" + strconv.Itoa(int(created.ID))

	other := providertest.New(t)
	if rec := callAPI(t, server, http.MethodPut, path, providerBody(t, map[string]any{"issuer_url": other.URL, "client_secret": ""}), admin.Token); rec.Code != http.StatusBadRequest {
		t.Fatalf("the secret went to another address: %d %s", rec.Code, rec.Body)
	}
	lena, _ := addUser(t, server, "lena@example.com", domain.RoleViewer)
	if err := server.auth.SignInProviders().Connect(ctx, &domain.UserIdentity{UserID: lena.ID, ProviderID: created.ID, Subject: "1"}); err != nil {
		t.Fatal(err)
	}
	if rec := callAPI(t, server, http.MethodPut, path, providerBody(t, map[string]any{"kind": "github", "issuer_url": other.URL}), admin.Token); rec.Code != http.StatusConflict {
		t.Fatalf("connections moved to another provider: %d %s", rec.Code, rec.Body)
	}
	for _, kind := range []string{"pocketid", "other"} {
		if rec := callAPI(t, server, http.MethodPut, path, providerBody(t, map[string]any{"kind": kind, "issuer_url": provider.URL}), admin.Token); rec.Code != http.StatusOK {
			t.Fatalf("another preset for the same address: %d %s", rec.Code, rec.Body)
		}
	}
	provider.Close()
	if rec := callAPI(t, server, http.MethodPut, path, providerBody(t, map[string]any{"issuer_url": provider.URL, "client_secret": "", "newcomers": "nobody"}), admin.Token); rec.Code != http.StatusOK {
		t.Fatalf("other rules while the provider is down: %d %s", rec.Code, rec.Body)
	}
	if stored, err := server.auth.SignInProviderByID(ctx, created.ID); err != nil || stored.ClientSecret != providertest.ClientSecret || stored.Newcomers != domain.NewcomersNobody {
		t.Fatalf("got %+v, %v", stored, err)
	}

	if rec := callAPI(t, server, http.MethodGet, "/api/v1/auth/config", "", ""); !strings.Contains(rec.Body.String(), `"providers":[{"id":`+strconv.Itoa(int(created.ID))+`,"name":"Home","kind":"other"}]`) {
		t.Fatalf("sign-in page: %s", rec.Body)
	}
	if rec := callAPI(t, server, http.MethodPatch, "/api/v1/settings/auth", `{"local_login_disabled":true}`, admin.Token); rec.Code != http.StatusOK {
		t.Fatalf("passwords off: %d %s", rec.Code, rec.Body)
	}
	if rec := callAPI(t, server, http.MethodDelete, path, "", admin.Token); rec.Code != http.StatusConflict {
		t.Fatalf("the last way to sign in was deleted: %d", rec.Code)
	}
	if rec := callAPI(t, server, http.MethodPut, path, providerBody(t, map[string]any{"issuer_url": provider.URL, "client_secret": "", "enabled": false}), admin.Token); rec.Code != http.StatusConflict {
		t.Fatalf("the last way to sign in was switched off: %d", rec.Code)
	}
	if rec := callAPI(t, server, http.MethodPatch, "/api/v1/settings/auth", `{"local_login_disabled":false}`, admin.Token); rec.Code != http.StatusOK {
		t.Fatalf("passwords on: %d %s", rec.Code, rec.Body)
	}
	if rec := callAPI(t, server, http.MethodDelete, path, "", admin.Token); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := callAPI(t, server, http.MethodPatch, "/api/v1/settings/auth", `{"local_login_disabled":true}`, admin.Token); rec.Code != http.StatusBadRequest {
		t.Fatalf("passwords off without a provider: %d", rec.Code)
	}
}

// throughProvider goes to the provider and back. It returns the answer and the new session.
func throughProvider(t *testing.T, server *Server, provider *providertest.Provider, method, start, token string) (int, string, string) {
	t.Helper()
	begun := callAPI(t, server, method, start, "", token)
	var answer struct{ URL string }
	if err := json.Unmarshal(begun.Body.Bytes(), &answer); err != nil || answer.URL == "" {
		t.Fatalf("%s: %d %s", start, begun.Code, begun.Body)
	}
	code, state := provider.Visit(t, answer.URL)
	var browser *http.Cookie
	for _, cookie := range begun.Result().Cookies() {
		if strings.HasSuffix(cookie.Name, "portlyn_oidc") {
			browser = cookie
		}
	}
	rec := callAPI(t, server, http.MethodGet, "/api/v1/auth/oidc/callback?code="+code+"&state="+state, "", token, browser)
	session := ""
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "portlyn_session" {
			session = cookie.Value
		}
	}
	return rec.Code, rec.Body.String(), session
}

func TestSignInThroughAProviderOverTheAPI(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	provider := providertest.New(t)
	settings := &domain.SignInProvider{Name: "Home", Kind: domain.ProviderKindOther, Enabled: true, IssuerURL: provider.URL, ClientID: providertest.ClientID, ClientSecret: providertest.ClientSecret, Newcomers: domain.NewcomersEverybody, ApproveNewcomers: true}
	if err := server.auth.SignInProviders().Save(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	run := func(method, start, token string) (int, string, string) {
		t.Helper()
		return throughProvider(t, server, provider, method, start, token)
	}

	if code, body, _ := run(http.MethodGet, "/api/v1/auth/oidc/start", ""); code != http.StatusForbidden || !strings.Contains(body, "awaiting_approval") {
		t.Fatalf("newcomer: %d %s", code, body)
	}
	if waiting := waitingAccounts([]domain.User{{Email: "max@example.com"}, {Email: "lena@example.com", AwaitingApproval: true}}); len(waiting) != 1 || waiting[0]["names"].([]string)[0] != "lena@example.com" {
		t.Fatalf("warnings %v", waiting)
	}
	_, admin := addUser(t, server, "root@example.com", domain.RoleAdmin)
	lena, err := server.users.GetByEmail(context.Background(), "lena@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if rec := callAPI(t, server, http.MethodPatch, "/api/v1/users/"+strconv.Itoa(int(lena.ID)), `{"active":true}`, admin.Token); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"awaiting_approval":false`) {
		t.Fatalf("approve: %d %s", rec.Code, rec.Body)
	}
	code, body, session := run(http.MethodGet, "/api/v1/auth/oidc/start?provider="+strconv.Itoa(int(settings.ID)), "")
	if code != http.StatusOK || session == "" {
		t.Fatalf("approved: %d %s", code, body)
	}
	if rec := callAPI(t, server, http.MethodGet, "/api/v1/me", "", session); !strings.Contains(rec.Body.String(), `"sign_in_provider_id":`+strconv.Itoa(int(settings.ID))) {
		t.Fatalf("me: %s", rec.Body)
	}
	if rec := callAPI(t, server, http.MethodGet, "/api/v1/users", "", admin.Token); !strings.Contains(rec.Body.String(), `"sign_in_providers":["Home"]`) {
		t.Fatalf("users: %s", rec.Body)
	}
	if rec := callAPI(t, server, http.MethodDelete, "/api/v1/me/connections/"+strconv.Itoa(int(settings.ID)), "", session); rec.Code != http.StatusConflict {
		t.Fatalf("the only way in was taken away: %d", rec.Code)
	}
	if rec := callAPI(t, server, http.MethodPost, "/api/v1/auth/logout", "", session); !strings.Contains(rec.Body.String(), provider.URL+"/logout") {
		t.Fatalf("sign out: %s", rec.Body)
	}

	if code, body, _ := run(http.MethodPost, "/api/v1/sign-in-providers/"+strconv.Itoa(int(settings.ID))+"/test", admin.Token); code != http.StatusOK || !strings.Contains(body, `"outcome":"signs_in"`) {
		t.Fatalf("test: %d %s", code, body)
	}
	provider.Claims["sub"] = "root"
	if code, body, _ := run(http.MethodPost, "/api/v1/me/connections/"+strconv.Itoa(int(settings.ID)), admin.Token); code != http.StatusOK || !strings.Contains(body, `"connected":"Home"`) {
		t.Fatalf("connect: %d %s", code, body)
	}
	if rec := callAPI(t, server, http.MethodDelete, "/api/v1/me/connections/"+strconv.Itoa(int(settings.ID)), "", admin.Token); rec.Code != http.StatusConflict {
		t.Fatalf("an account without a password: %d", rec.Code)
	}
}
