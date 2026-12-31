package http

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"portlyn/internal/access"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

func TestWhyAUserGetsIn(t *testing.T) {
	lena := &domain.User{ID: 5, Email: "lena@example.com", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
	family := domain.ServiceGroup{ID: 1, Name: "Media", DefaultAccessPolicy: domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedGroups: domain.JSONUintSlice{3}}}
	named := domain.JSONUintSlice{5}
	through := func(user *domain.User, groups, providers []uint, service domain.Service) string {
		terms, _ := access.Of(service)
		return accessThrough(user, groups, providers, terms)
	}
	for name, tc := range map[string]struct {
		service   domain.Service
		groups    []uint
		providers []uint
		want      string
	}{
		"public":                    {service: domain.Service{AccessMode: domain.AccessModePublic}, want: "public"},
		"account":                   {service: domain.Service{AccessMode: domain.AccessModeAuthenticated}, want: "account"},
		"single sign-on only":       {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodOIDCOnly, AllowedUsers: named}},
		"connected":                 {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodOIDCOnly, AllowedUsers: named}, providers: []uint{2}, want: "direct"},
		"connected, not named":      {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodOIDCOnly}, providers: []uint{2}},
		"another provider":          {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodOIDCOnly, AccessMethodConfig: domain.JSONObject{"provider_ids": []uint{3}}, AllowedUsers: named}, providers: []uint{2}},
		"pin":                       {service: domain.Service{AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN}, want: "pin"},
		"pin and people":            {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodPIN, AllowedUsers: named}},
		"certificate":               {service: domain.Service{AccessMode: domain.AccessModePublic, AccessMethod: domain.AccessMethodClientCert}, want: "certificate"},
		"certificate and people":    {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodClientCert, AllowedUsers: named}, want: "direct"},
		"certificate of others":     {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodClientCert}},
		"certificate or account":    {service: domain.Service{AccessMode: domain.AccessModeAuthenticated, AccessMethodConfig: domain.JSONObject{"client_cert": "accepted"}}, want: "account"},
		"terminal of a PIN group":   {service: domain.Service{AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN, TargetURL: "ssh://10.0.0.2"}, want: "account"},
		"nobody":                    {service: domain.Service{AccessMode: domain.AccessModeRestricted}},
		"role":                      {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedRoles: domain.JSONStringSlice{"viewer"}, AllowedUsers: named}, want: "role"},
		"group":                     {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedGroups: domain.JSONUintSlice{3}}, groups: []uint{3}, want: "group"},
		"direct":                    {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedUsers: named}, want: "direct"},
		"somebody else":             {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{6}}},
		"service group":             {service: domain.Service{UseGroupPolicy: true, ServiceGroups: []domain.ServiceGroup{family}}},
		"service group, and direct": {service: domain.Service{UseGroupPolicy: true, ServiceGroups: []domain.ServiceGroup{family}, AllowedUsers: named}, want: "direct"},
	} {
		if got := through(lena, tc.groups, tc.providers, tc.service); got != tc.want {
			t.Errorf("%s: %q instead of %q", name, got, tc.want)
		}
	}
	token := *lena
	token.ViaAPIToken = true
	if got := through(&token, nil, nil, domain.Service{AccessMode: domain.AccessModeRestricted, AllowedUsers: named}); got != "" {
		t.Errorf("an API token gets in as the person who made it: %q", got)
	}
}

func TestDirectAccessFromTheUserPage(t *testing.T) {
	h := newPeopleHub(t)
	lena, login := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	photos := addService(t, h.Server, restricted("Photos"))
	wiki := addService(t, h.Server, domain.Service{Name: "Wiki", AccessMode: domain.AccessModeAuthenticated, Enabled: true})
	person := func(service domain.Service, user uint) string {
		return fmt.Sprintf("/services/%d/people/%d", service.ID, user)
	}
	decision := func() string {
		t.Helper()
		if err := h.db.Model(&domain.Service{}).Where("id = ?", photos.ID).Update("last_deployed_at", time.Now().UTC()).Error; err != nil {
			t.Fatal(err)
		}
		var out explainResponse
		h.want(http.StatusOK, http.MethodPost, fmt.Sprintf("/services/%d/explain", photos.ID), map[string]any{"user_email": lena.Email, "client_ip": "203.0.113.5"}, h.admin, &out)
		return out.Decision
	}

	if got := decision(); got != "deny_restricted_policy" {
		t.Fatalf("before: %s", got)
	}
	h.want(http.StatusConflict, http.MethodPut, person(wiki, lena.ID), nil, h.admin, nil)
	h.want(http.StatusNotFound, http.MethodPut, person(photos, 999), nil, h.admin, nil)
	h.want(http.StatusNoContent, http.MethodPut, person(photos, lena.ID), nil, h.admin, nil)
	h.want(http.StatusNoContent, http.MethodPut, person(photos, lena.ID), nil, h.admin, nil)
	if got := decision(); got != "allowed" {
		t.Fatalf("after: %s", got)
	}
	if got := h.appsOf(login.Token); !slices.Equal(got, []string{"Photos", "Wiki"}) {
		t.Fatalf("sees %v", got)
	}
	var list []userServiceResponse
	h.want(http.StatusOK, http.MethodGet, fmt.Sprintf("/users/%d/services", lena.ID), nil, h.admin, &list)
	if len(list) != 2 || list[0].Through != "direct" || !list[0].Direct || !list[0].CanBeDirect || list[1].Through != "account" || list[1].CanBeDirect {
		t.Fatalf("%+v", list)
	}
	h.want(http.StatusNoContent, http.MethodDelete, person(photos, lena.ID), nil, h.admin, nil)
	if got := h.appsOf(login.Token); !slices.Equal(got, []string{"Wiki"}) {
		t.Fatalf("still sees %v", got)
	}
}

func TestServicesOnlyNamePeopleWhoExist(t *testing.T) {
	h := newPeopleHub(t)
	lena, _ := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	photos := addService(t, h.Server, restricted("Photos"))
	policy := map[string]any{"access_mode": "restricted", "allowed_users": []uint{999, lena.ID, lena.ID}}
	h.want(http.StatusOK, http.MethodPatch, fmt.Sprintf("/services/%d", photos.ID), map[string]any{"target_url": "http://192.168.1.10:80", "access_policy": policy}, h.admin, nil)
	after, err := h.services.GetByID(context.Background(), photos.ID)
	if err != nil || !slices.Equal(after.AllowedUsers, domain.JSONUintSlice{lena.ID}) {
		t.Fatalf("%v, %v", after.AllowedUsers, err)
	}
}

func TestAskingForAccess(t *testing.T) {
	h := newPeopleHub(t)
	lena, login := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	photos, files := addService(t, h.Server, restricted("Photos")), addService(t, h.Server, restricted("Files"))
	pin := restricted("Safe")
	pin.AccessMethod = domain.AccessMethodPIN
	pin = addService(t, h.Server, pin)

	ask := func(service domain.Service, status int) string {
		t.Helper()
		var out ownAccessRequest
		h.want(status, http.MethodPost, "/me/access-requests", map[string]any{"service_id": service.ID}, login.Token, &out)
		return out.Status
	}
	waiting := func() []accessRequestResponse {
		t.Helper()
		var out []accessRequestResponse
		h.want(http.StatusOK, http.MethodGet, "/access-requests", nil, h.admin, &out)
		return out
	}

	ask(pin, http.StatusConflict)
	if ask(photos, http.StatusOK) != "open" || ask(photos, http.StatusOK) != "open" || ask(files, http.StatusOK) != "open" {
		t.Fatal("not open")
	}
	open := waiting()
	if len(open) != 2 || open[0].ServiceName != "Photos" || open[0].UserEmail != "lena@example.com" {
		t.Fatalf("%+v", open)
	}
	h.want(http.StatusNoContent, http.MethodPost, fmt.Sprintf("/access-requests/%d/allow", open[0].ID), nil, h.admin, nil)
	h.want(http.StatusNotFound, http.MethodPost, fmt.Sprintf("/access-requests/%d/refuse", open[0].ID), nil, h.admin, nil)
	if got := h.appsOf(login.Token); !slices.Equal(got, []string{"Photos"}) {
		t.Fatalf("sees %v", got)
	}
	if ask(photos, http.StatusOK) != "allowed" {
		t.Fatal("asks for what is there already")
	}

	h.want(http.StatusNoContent, http.MethodPost, fmt.Sprintf("/access-requests/%d/refuse", open[1].ID), nil, h.admin, nil)
	if ask(files, http.StatusOK) != "refused" || len(waiting()) != 0 {
		t.Fatal("a refusal does not last")
	}
	if err := h.db.Model(&domain.AccessRequest{}).Where("user_id = ?", lena.ID).Update("refused_at", time.Now().UTC().AddDate(0, 0, -8)).Error; err != nil {
		t.Fatal(err)
	}
	if ask(files, http.StatusOK) != "open" {
		t.Fatal("cannot ask again after a week")
	}

	if _, err := h.services.SetPerson(context.Background(), files.ID, lena.ID, true); err != nil {
		t.Fatal(err)
	}
	if left := waiting(); len(left) != 0 {
		t.Fatalf("settled requests are still listed: %+v", left)
	}
	for i := range 5 {
		ask(addService(t, h.Server, restricted(fmt.Sprintf("App%d", i))), http.StatusOK)
	}
	ask(addService(t, h.Server, restricted("One-more")), http.StatusTooManyRequests)
}

func TestSettledRequestsDoNotCount(t *testing.T) {
	h := newPeopleHub(t)
	_, login := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	services := make([]domain.Service, 6)
	for i := range services {
		services[i] = addService(t, h.Server, restricted(fmt.Sprintf("App%d", i)))
	}
	ask := func(service domain.Service, status int) {
		t.Helper()
		h.want(status, http.MethodPost, "/me/access-requests", map[string]any{"service_id": service.ID}, login.Token, nil)
	}
	for _, service := range services[:5] {
		ask(service, http.StatusOK)
	}
	ask(services[5], http.StatusTooManyRequests)
	h.want(http.StatusOK, http.MethodPatch, fmt.Sprintf("/services/%d", services[0].ID), map[string]any{"access_policy": map[string]any{"access_mode": "authenticated"}}, h.admin, nil)
	ask(services[5], http.StatusOK)
}

func TestSavingAServiceKeepsWhoIsLetIn(t *testing.T) {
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
	if err := h.services.Update(ctx, old); err != nil {
		t.Fatal(err)
	}
	people := func() domain.JSONUintSlice {
		t.Helper()
		after, err := h.services.GetByID(ctx, service.ID)
		if err != nil {
			t.Fatal(err)
		}
		return after.AllowedUsers
	}
	if got := people(); len(got) != 0 {
		t.Fatalf("an older copy lets %v in again", got)
	}
	policy := map[string]any{"access_policy": map[string]any{"access_mode": "restricted", "allowed_users": []uint{lena.ID}}}
	h.want(http.StatusOK, http.MethodPatch, fmt.Sprintf("/services/%d", service.ID), policy, h.admin, nil)
	if got := people(); !slices.Equal(got, domain.JSONUintSlice{lena.ID}) {
		t.Fatalf("the choice in the form is lost: %v", got)
	}
	h.want(http.StatusOK, http.MethodPatch, fmt.Sprintf("/services/%d", service.ID), map[string]any{"name": "Pictures"}, h.admin, nil)
	if got := people(); !slices.Equal(got, domain.JSONUintSlice{lena.ID}) {
		t.Fatalf("a new name takes access away: %v", got)
	}
}

func TestTakingAccessAwayTwiceClearsTheRouteAgain(t *testing.T) {
	h := newPeopleHub(t)
	lena, _ := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	service := addService(t, h.Server, restricted("Photos"))
	routeChanged := h.watchRoutes()
	h.want(http.StatusNoContent, http.MethodDelete, fmt.Sprintf("/services/%d/people/%d", service.ID, lena.ID), nil, h.admin, nil)
	if !routeChanged() {
		t.Fatal("a second try does not reach the other hubs")
	}
}

// watchRoutes returns a function that waits for the next change of a route.
func (h *hub) watchRoutes() func() bool {
	bus := proxy.NewInMemoryConfigBus()
	events := bus.SubscribeRouteChanged(h.t.Context())
	h.proxy = proxy.NewManager(store.NewRoutingStore(h.db), proxy.NewInMemoryConfigCache(), bus, h.auth, nil, nil, nil, proxy.ManagerOptions{ServiceDeploymentStore: h.services})
	return func() bool {
		select {
		case <-events:
			return true
		case <-time.After(time.Second):
			return false
		}
	}
}
