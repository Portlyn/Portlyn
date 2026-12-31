package http

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"portlyn/internal/domain"
	"portlyn/internal/lockdown"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

func TestAProviderAndACertificateStayTogether(t *testing.T) {
	h := newPeopleHub(t)
	service := addService(t, h.Server, domain.Service{Name: "Photos", AccessMode: domain.AccessModeAuthenticated, Enabled: true})
	path := fmt.Sprintf("/services/%d", service.ID)
	var answer struct {
		Config map[string]any `json:"access_method_config"`
	}
	save := func(config map[string]any) string {
		t.Helper()
		answer.Config = nil
		h.want(http.StatusOK, http.MethodPatch, path, map[string]any{"access_method": "oidc_only", "access_method_config": config}, h.admin, &answer)
		return fmt.Sprintf("%v %v", answer.Config["client_cert"], answer.Config["provider_ids"])
	}
	if got := save(map[string]any{"provider_ids": []uint{3}, "client_cert": "required"}); got != "required [3]" {
		t.Fatalf("saved as %s", got)
	}
	if got := save(map[string]any{"provider_ids": []uint{4}}); got != "required [4]" {
		t.Fatalf("a client that does not know certificates drops the demand: %s", got)
	}
	if got := save(map[string]any{"provider_ids": []uint{4}, "client_cert": ""}); got != "<nil> [4]" {
		t.Fatalf("the demand cannot be removed: %s", got)
	}
}

func TestAnOlderCopyWithTargetsLetsNobodyIn(t *testing.T) {
	h := newPeopleHub(t)
	ctx := context.Background()
	lena, _ := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	service := restricted("Photos")
	service.AllowedUsers = domain.JSONUintSlice{lena.ID}
	service = addService(t, h.Server, service)
	old, err := h.services.GetByID(ctx, service.ID)
	if err != nil {
		t.Fatal(err)
	}
	h.want(http.StatusNoContent, http.MethodDelete, fmt.Sprintf("/services/%d/people/%d", service.ID, lena.ID), nil, h.admin, nil)
	if err := h.services.UpdateWithTargets(ctx, old); err != nil {
		t.Fatal(err)
	}
	if after, err := h.services.GetByID(ctx, service.ID); err != nil || len(after.AllowedUsers) != 0 {
		t.Fatalf("lets %v in again (%v)", after.AllowedUsers, err)
	}
}

func TestALabelForgetsThePeopleOfBefore(t *testing.T) {
	c := &containerSync{}
	wish := labelledService{access: labelAccessPublic, fixed: []string{fixedAccess}}
	service := &domain.Service{AccessMode: domain.AccessModePublic, AccessMethod: domain.AccessMethodSession, Path: "/", AllowedUsers: domain.JSONUintSlice{5}}
	columns := c.differences(service, &domain.ServiceContainer{}, wish)
	if people, ok := columns["allowed_users"].(domain.JSONUintSlice); !ok || len(people) != 0 {
		t.Fatalf("%+v", columns)
	}
}

// The start page, the hand-over to a service and the tester have to follow the
// proxy, also during a lockdown.
func TestEveryListKnowsAboutALockdown(t *testing.T) {
	h := newPeopleHub(t)
	lock, err := lockdown.New(context.Background(), store.NewLockdownStore(h.db), h.logger)
	if err != nil {
		t.Fatal(err)
	}
	h.SetAccessControl(h.networks, lock)
	_, login := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	addService(t, h.Server, domain.Service{
		Name: "Files", AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodEmailCode,
		AccessMethodConfig: domain.JSONObject{"allowed_emails": []string{"tom@example.com"}}, Enabled: true,
	})
	handOver := func() int {
		return callAPI(t, h.Server, http.MethodPost, "/api/v1/route-auth/session-bridge-token", `{"host":"files.example.com"}`, login.Token).Code
	}
	if got := h.appsOf(login.Token); len(got) != 0 {
		t.Fatalf("sees %v, but gets no code", got)
	}
	if got := handOver(); got != http.StatusForbidden {
		t.Fatalf("handed over: %d", got)
	}
	h.want(http.StatusOK, http.MethodPut, "/system/lockdown", map[string]any{"active": true}, h.admin, nil)
	if got := h.appsOf(login.Token); !slices.Equal(got, []string{"Files"}) {
		t.Fatalf("an account opens it now, but the list has %v", got)
	}
	if got := handOver(); got != http.StatusOK {
		t.Fatalf("an account opens it now, but the hand-over answers %d", got)
	}
}

func TestTheTesterKnowsDevicesPeopleAndProviders(t *testing.T) {
	hub := newHub(t).on()
	ctx := context.Background()
	hub.proxy = proxy.NewManager(store.NewRoutingStore(hub.db), nil, nil, hub.auth, nil, nil, nil, proxy.ManagerOptions{ServiceDeploymentStore: hub.services})
	lena, _ := hub.member("lena@example.com")
	if status := hub.call(http.MethodPost, "/clients", fmt.Sprintf(`{"name":"Laptop","user_id":%d}`, lena.ID), nil); status != http.StatusCreated {
		t.Fatalf("add device: %d", status)
	}
	devices, err := hub.clients.List(ctx)
	if err != nil || len(devices) != 1 {
		t.Fatalf("%d devices, %v", len(devices), err)
	}
	address := strings.TrimSuffix(devices[0].WGTunnelIP, "/32")
	service := addService(t, hub.Server, restricted("Photos"))
	path := fmt.Sprintf("/services/%d", service.ID)
	explain := func(body string) (string, string) {
		t.Helper()
		var out explainResponse
		if status := hub.call(http.MethodPost, path+"/explain", body, &out); status != http.StatusOK {
			t.Fatal(status)
		}
		var text strings.Builder
		for _, step := range out.Steps {
			text.WriteString(step.Name + ": " + step.Message + "\n")
		}
		return out.Decision, text.String()
	}
	change := func(body string) {
		t.Helper()
		if status := hub.call(http.MethodPatch, path, body, nil); status != http.StatusOK {
			t.Fatalf("%s: %d", body, status)
		}
	}
	hub.db.Model(&domain.Domain{}).Where("1 = 1").Update("ip_allowlist", domain.JSONStringSlice{})

	byDevice, byName := `{"client_ip":"`+address+`"}`, `{"user_email":"lena@example.com"}`
	check := func(when, body, want string) {
		t.Helper()
		if got, text := explain(body); got != want {
			t.Errorf("%s, %s: %s\n%s", when, body, got, text)
		}
	}
	change(`{"name":"Pictures"}`)
	check("nobody named", byDevice, "deny_restricted_policy")
	change(fmt.Sprintf(`{"access_policy":{"access_mode":"restricted","allowed_users":[%d]}}`, lena.ID))
	check("Lena named", byDevice, "allowed")
	check("Lena named", byName, "allowed")
	if _, text := explain(byDevice); !strings.Contains(text, "Laptop signs its person in") || !strings.Contains(text, "allowed for this service directly") {
		t.Errorf("says nothing about the device:\n%s", text)
	}
	change(`{"device_sign_in_disabled":true}`)
	check("no sign-in by device", byDevice, "deny_unauthenticated")
	change(`{"device_sign_in_disabled":false,"devices_only":true}`)
	check("only devices", byDevice, "allowed")
	check("only devices", byName, "deny_devices_only")
	change(`{"devices_only":false,"access_method":"oidc_only","access_method_config":{"provider_ids":[3]}}`)
	check("a provider", byDevice, "deny_unauthenticated")
	check("a provider", byName, "deny_not_sso")
	change(`{"access_method":"pin","access_method_config":{"pin":"1234"}}`)
	check("a PIN where only some get in", byName, "deny_restricted_policy")
}
