package http

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestWhyAUserGetsIn(t *testing.T) {
	lena := &domain.User{ID: 5, Email: "lena@example.com", Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
	family := domain.ServiceGroup{ID: 1, Name: "Media", DefaultAccessPolicy: domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedGroups: domain.JSONUintSlice{3}}}
	named := domain.JSONUintSlice{5}
	for name, tc := range map[string]struct {
		service domain.Service
		groups  []uint
		want    string
	}{
		"public":                    {service: domain.Service{AccessMode: domain.AccessModePublic}, want: "public"},
		"account":                   {service: domain.Service{AccessMode: domain.AccessModeAuthenticated}, want: "account"},
		"single sign-on only":       {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodOIDCOnly, AllowedUsers: named}},
		"pin":                       {service: domain.Service{AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodPIN}, want: "pin"},
		"pin and people":            {service: domain.Service{AccessMode: domain.AccessModeRestricted, AccessMethod: domain.AccessMethodPIN, AllowedUsers: named}},
		"nobody":                    {service: domain.Service{AccessMode: domain.AccessModeRestricted}},
		"role":                      {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedRoles: domain.JSONStringSlice{"viewer"}, AllowedUsers: named}, want: "role"},
		"group":                     {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedGroups: domain.JSONUintSlice{3}}, groups: []uint{3}, want: "group"},
		"direct":                    {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedUsers: named}, want: "direct"},
		"somebody else":             {service: domain.Service{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{6}}},
		"service group":             {service: domain.Service{UseGroupPolicy: true, ServiceGroups: []domain.ServiceGroup{family}}},
		"service group, and direct": {service: domain.Service{UseGroupPolicy: true, ServiceGroups: []domain.ServiceGroup{family}, AllowedUsers: named}, want: "direct"},
	} {
		if got := accessThrough(lena, tc.groups, tc.service); got != tc.want {
			t.Errorf("%s: %q instead of %q", name, got, tc.want)
		}
	}
	token := *lena
	token.ViaAPIToken = true
	if got := accessThrough(&token, nil, domain.Service{AccessMode: domain.AccessModeRestricted, AllowedUsers: named}); got != "" {
		t.Errorf("an API token gets in as the person who made it: %q", got)
	}
}

func TestDirectAccessFromTheUserPage(t *testing.T) {
	h := newHub(t)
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
	h := newHub(t)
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
	h := newHub(t)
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
	for i := range 4 {
		ask(addService(t, h.Server, restricted(fmt.Sprintf("App%d", i))), http.StatusOK)
	}
	ask(addService(t, h.Server, restricted("One-more")), http.StatusTooManyRequests)
}
