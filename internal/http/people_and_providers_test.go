package http

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/auth/providertest"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func (h *hub) provider(settings domain.SignInProvider) (*providertest.Provider, *domain.SignInProvider) {
	h.t.Helper()
	provider := providertest.New(h.t)
	settings.Name, settings.Kind, settings.Enabled, settings.IssuerURL = "Home", domain.ProviderKindOther, true, provider.URL
	settings.ClientID, settings.ClientSecret = providertest.ClientID, providertest.ClientSecret
	if err := h.auth.SignInProviders().Save(context.Background(), &settings); err != nil {
		h.t.Fatal(err)
	}
	return provider, &settings
}

func (h *hub) turnPasswordsOff() {
	h.t.Helper()
	settings, err := h.appSettings.Get(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	settings.LocalLoginDisabled = true
	if err := h.appSettings.Upsert(context.Background(), settings); err != nil {
		h.t.Fatal(err)
	}
}

func TestInvitationsWithoutPasswords(t *testing.T) {
	h := newPeopleHub(t)
	provider, settings := h.provider(domain.SignInProvider{Newcomers: domain.NewcomersNobody})
	h.turnPasswordsOff()
	create := func(body map[string]any, status int, code string) {
		t.Helper()
		body["role"] = domain.RoleViewer
		if rec := h.want(status, http.MethodPost, "/invitations", body, h.admin, nil); !strings.Contains(rec.Body.String(), code) {
			t.Fatalf("%s instead of %s", rec.Body, code)
		}
	}
	create(map[string]any{"email": "lena@example.com"}, http.StatusConflict, "no_provider_for_invitation")
	settings.LinkByEmail = true
	if err := h.auth.SignInProviders().Save(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	create(map[string]any{"name": "Lena"}, http.StatusConflict, "email_needed")

	photos := addService(t, h.Server, restricted("Photos"))
	invitation := h.invite(map[string]any{"email": "lena@example.com", "service_ids": []uint{photos.ID}})
	var opened struct {
		Providers []auth.OfferedProvider `json:"providers"`
	}
	h.want(http.StatusOK, http.MethodPost, "/auth/invitation/open", map[string]any{"token": invitation.token()}, "", &opened)
	if len(opened.Providers) != 1 || opened.Providers[0].Name != "Home" {
		t.Fatalf("%+v", opened)
	}
	h.want(http.StatusConflict, http.MethodPost, "/auth/invitation/accept", accept(invitation.token(), ""), "", nil)
	h.want(http.StatusConflict, http.MethodPost, "/auth/invitation/passkey/begin", map[string]any{"token": invitation.token()}, "", nil)

	routeChanged := h.watchRoutes()
	code, body, session := throughProvider(t, h.Server, provider, http.MethodGet, "/api/v1/auth/oidc/start", "")
	if code != http.StatusOK || session == "" {
		t.Fatalf("%d %s", code, body)
	}
	if !routeChanged() {
		t.Fatal("the services do not know the new person yet")
	}
	if got := h.appsOf(session); !slices.Equal(got, []string{"Photos"}) {
		t.Fatalf("sees %v", got)
	}
	h.want(http.StatusNotFound, http.MethodPost, "/auth/invitation/open", map[string]any{"token": invitation.token()}, "", nil)
}

func TestAskingForAServiceOfOneProvider(t *testing.T) {
	h := newPeopleHub(t)
	_, settings := h.provider(domain.SignInProvider{Newcomers: domain.NewcomersNobody})
	photos := restricted("Photos")
	photos.AccessMethod, photos.AccessMethodConfig = domain.AccessMethodOIDCOnly, domain.JSONObject{"provider_ids": []uint{settings.ID}}
	photos = addService(t, h.Server, photos)
	lena, login := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)

	ask := map[string]any{"service_id": photos.ID}
	h.want(http.StatusConflict, http.MethodPost, "/me/access-requests", ask, login.Token, nil)
	if err := h.auth.SignInProviders().Connect(context.Background(), &domain.UserIdentity{UserID: lena.ID, ProviderID: settings.ID, Subject: "lena"}); err != nil {
		t.Fatal(err)
	}
	h.want(http.StatusOK, http.MethodPost, "/me/access-requests", ask, login.Token, nil)
	var waiting []accessRequestResponse
	h.want(http.StatusOK, http.MethodGet, "/access-requests", nil, h.admin, &waiting)
	if len(waiting) != 1 {
		t.Fatalf("%+v", waiting)
	}
	h.want(http.StatusNoContent, http.MethodPost, fmt.Sprintf("/access-requests/%d/allow", waiting[0].ID), nil, h.admin, nil)

	var services []userServiceResponse
	h.want(http.StatusOK, http.MethodGet, fmt.Sprintf("/users/%d/services", lena.ID), nil, h.admin, &services)
	if len(services) != 1 || services[0].Through != domain.AccessDirect {
		t.Fatalf("%+v", services)
	}
	var start struct {
		Apps []myApp `json:"apps"`
	}
	h.want(http.StatusOK, http.MethodGet, "/me/apps", nil, login.Token, &start)
	if len(start.Apps) != 1 || !slices.Equal(h.appsOf(login.Token), []string{"Photos"}) {
		t.Fatalf("start page: %+v", start.Apps)
	}
}

func TestTheLastWayIntoAnAccountStays(t *testing.T) {
	h := newPeopleHub(t)
	h.webauthn = auth.NewWebAuthnService(store.NewUserCredentialStore(h.db), h.users)
	_, settings := h.provider(domain.SignInProvider{Newcomers: domain.NewcomersNobody})
	lena, login := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	passkey := &domain.UserCredential{UserID: lena.ID, CredentialID: "one", PublicKey: "key"}
	if err := h.db.Create(passkey).Error; err != nil {
		t.Fatal(err)
	}
	deletePasskey := func(status int) {
		t.Helper()
		h.want(status, http.MethodDelete, fmt.Sprintf("/me/passkeys/%d", passkey.ID), nil, login.Token, nil)
	}
	disconnect := func(status int) {
		t.Helper()
		h.want(status, http.MethodDelete, fmt.Sprintf("/me/connections/%d", settings.ID), nil, login.Token, nil)
	}
	connect := func() {
		t.Helper()
		if err := h.auth.SignInProviders().Connect(context.Background(), &domain.UserIdentity{UserID: lena.ID, ProviderID: settings.ID, Subject: "lena"}); err != nil {
			t.Fatal(err)
		}
	}

	deletePasskey(http.StatusConflict)
	connect()
	disconnect(http.StatusNoContent)
	connect()
	deletePasskey(http.StatusNoContent)
	disconnect(http.StatusConflict)
}
