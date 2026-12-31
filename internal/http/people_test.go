package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

type hub struct {
	*Server
	t     *testing.T
	admin string
}

func newPeopleHub(t *testing.T) *hub {
	server, cleanup := newIntegrationServer(t)
	t.Cleanup(cleanup)
	server.proxy = proxy.NewManager(store.NewRoutingStore(server.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(), server.auth, nil, nil, nil, proxy.ManagerOptions{ServiceDeploymentStore: server.services})
	server.auth.SetAPITokenStore(server.apiTokens)
	_, login := addUser(t, server, "admin@example.com", domain.RoleAdmin)
	return &hub{Server: server, t: t, admin: login.Token}
}

// want sends a request and checks the status. The answer goes into out.
func (h *hub) want(status int, method, path string, body any, token string, out any) *httptest.ResponseRecorder {
	h.t.Helper()
	raw := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			h.t.Fatal(err)
		}
		raw = string(encoded)
	}
	rec := callAPI(h.t, h.Server, method, "/api/v1"+path, raw, token)
	if rec.Code != status {
		h.t.Fatalf("%s %s: %d instead of %d: %s", method, path, rec.Code, status, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: %v: %s", method, path, err, rec.Body.String())
		}
	}
	return rec
}

type sent struct {
	ID        uint      `json:"id"`
	Link      string    `json:"link"`
	Mail      string    `json:"mail"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s sent) token() string {
	_, token, _ := strings.Cut(s.Link, "/invite#")
	return token
}

func (h *hub) invite(body map[string]any) sent {
	h.t.Helper()
	if body["role"] == nil {
		body["role"] = domain.RoleViewer
	}
	var out sent
	h.want(http.StatusCreated, http.MethodPost, "/invitations", body, h.admin, &out)
	if out.token() == "" {
		h.t.Fatalf("no link: %+v", out)
	}
	return out
}

func accept(token, email string) map[string]any {
	return map[string]any{"token": token, "email": email, "display_name": "Lena", "password": "correct horse"}
}

func (h *hub) appsOf(token string) []string {
	h.t.Helper()
	var apps []struct {
		Name string `json:"name"`
	}
	h.want(http.StatusOK, http.MethodGet, "/services", nil, token, &apps)
	names := make([]string, 0, len(apps))
	for _, app := range apps {
		names = append(names, app.Name)
	}
	slices.Sort(names)
	return names
}

func restricted(name string) domain.Service {
	return domain.Service{Name: name, AccessMode: domain.AccessModeRestricted, Enabled: true}
}

func TestAnInvitationLetsSomebodyInOnce(t *testing.T) {
	h := newPeopleHub(t)
	photos, media, private := addService(t, h.Server, restricted("Photos")), restricted("Media"), addService(t, h.Server, restricted("Private"))
	group := &domain.Group{Name: "Family"}
	if err := h.groups.Create(context.Background(), group); err != nil {
		t.Fatal(err)
	}
	media.AllowedGroups = domain.JSONUintSlice{group.ID}
	addService(t, h.Server, media)

	invitation := h.invite(map[string]any{"name": "Lena", "group_ids": []uint{group.ID}, "service_ids": []uint{photos.ID}})
	if left := time.Until(invitation.ExpiresAt); left < 6*24*time.Hour || left > 8*24*time.Hour {
		t.Errorf("valid for %s", left)
	}
	if invitation.Mail != mailOff {
		t.Errorf("mail %q without an email server", invitation.Mail)
	}
	stored, err := h.invitations.GetByID(context.Background(), invitation.ID)
	if err != nil || strings.Contains(stored.TokenHash, invitation.token()) {
		t.Fatalf("the token is stored: %v", err)
	}
	list := h.want(http.StatusOK, http.MethodGet, "/invitations", nil, h.admin, nil).Body.String()
	if !strings.Contains(list, "Lena") || strings.Contains(list, invitation.token()) || strings.Contains(list, stored.TokenHash) {
		t.Errorf("list: %s", list)
	}

	var person map[string]any
	h.want(http.StatusOK, http.MethodPost, "/auth/invitation/open", map[string]any{"token": invitation.token()}, "", &person)
	if person["name"] != "Lena" || person["email"] != "" {
		t.Errorf("%v", person)
	}
	h.want(http.StatusBadRequest, http.MethodPost, "/auth/invitation/accept", accept(invitation.token(), ""), "", nil)
	h.want(http.StatusConflict, http.MethodPost, "/auth/invitation/accept", accept(invitation.token(), "admin@example.com"), "", nil)

	var login struct {
		Token string      `json:"token"`
		User  domain.User `json:"user"`
	}
	h.want(http.StatusOK, http.MethodPost, "/auth/invitation/accept", accept(invitation.token(), "Lena@Example.com"), "", &login)
	if login.User.Email != "lena@example.com" || login.User.DisplayName != "Lena" || login.User.Role != domain.RoleViewer || login.User.MustChangePassword {
		t.Errorf("%+v", login.User)
	}
	if got := h.appsOf(login.Token); !slices.Equal(got, []string{"Media", "Photos"}) {
		t.Errorf("sees %v", got)
	}
	var start struct {
		Apps []myApp `json:"apps"`
	}
	h.want(http.StatusOK, http.MethodGet, "/me/apps", nil, login.Token, &start)
	if len(start.Apps) != 2 {
		t.Errorf("start page: %+v", start.Apps)
	}
	if item, err := h.services.GetByID(context.Background(), private.ID); err != nil || len(item.AllowedUsers) != 0 {
		t.Errorf("%v, %v", item.AllowedUsers, err)
	}
	h.want(http.StatusOK, http.MethodPost, "/auth/login", map[string]any{"email": "lena@example.com", "password": "correct horse"}, "", nil)
	h.want(http.StatusNotFound, http.MethodPost, "/auth/invitation/accept", accept(invitation.token(), "second@example.com"), "", nil)
	h.want(http.StatusNotFound, http.MethodPost, "/auth/invitation/open", map[string]any{"token": invitation.token()}, "", nil)
}

func TestAnInvitedAddressStaysWhatTheAdminChose(t *testing.T) {
	h := newPeopleHub(t)
	h.want(http.StatusConflict, http.MethodPost, "/invitations", map[string]any{"email": "admin@example.com", "role": "viewer"}, h.admin, nil)
	h.want(http.StatusBadRequest, http.MethodPost, "/invitations", map[string]any{"role": "viewer"}, h.admin, nil)
	h.want(http.StatusBadRequest, http.MethodPost, "/invitations", map[string]any{"name": "Lena", "role": "owner"}, h.admin, nil)
	open := addService(t, h.Server, domain.Service{Name: "Open", AccessMode: domain.AccessModeAuthenticated, Enabled: true})
	h.want(http.StatusConflict, http.MethodPost, "/invitations", map[string]any{"name": "Lena", "role": "viewer", "service_ids": []uint{open.ID}}, h.admin, nil)

	invitation := h.invite(map[string]any{"email": "Lena@example.com"})
	h.want(http.StatusConflict, http.MethodPost, "/invitations", map[string]any{"email": "lena@example.com", "role": "admin"}, h.admin, nil)
	var login struct {
		User domain.User `json:"user"`
	}
	h.want(http.StatusOK, http.MethodPost, "/auth/invitation/accept", accept(invitation.token(), "other@example.com"), "", &login)
	if login.User.Email != "lena@example.com" {
		t.Fatalf("got in as %s", login.User.Email)
	}
}

func TestOnlyAnAddressFromTheAdminCountsAsChecked(t *testing.T) {
	h := newPeopleHub(t)
	for email, chosen := range map[string]bool{"lena@example.com": false, "max@example.com": true} {
		body := map[string]any{"name": "Somebody"}
		if !chosen {
			body["email"] = email
		}
		h.want(http.StatusOK, http.MethodPost, "/auth/invitation/accept", accept(h.invite(body).token(), email), "", nil)
		user, err := h.users.GetByEmail(context.Background(), email)
		if err != nil || user.EmailSelfChosen != chosen {
			t.Errorf("%s: %+v, %v", email, user, err)
		}
		h.want(http.StatusOK, http.MethodPatch, fmt.Sprintf("/users/%d", user.ID), map[string]any{"email": "new-" + email}, h.admin, nil)
		if user, err = h.users.GetByID(context.Background(), user.ID); err != nil || user.EmailSelfChosen {
			t.Errorf("%s after the admin changed it: %v", email, err)
		}
	}
}

func TestInvitationLinksThatStopWorking(t *testing.T) {
	h := newPeopleHub(t)
	open := func(token string, status int) {
		t.Helper()
		h.want(status, http.MethodPost, "/auth/invitation/open", map[string]any{"token": token}, "", nil)
	}
	renewed := h.invite(map[string]any{"name": "Lena"})
	var again sent
	h.want(http.StatusOK, http.MethodPost, fmt.Sprintf("/invitations/%d/renew", renewed.ID), nil, h.admin, &again)
	open(renewed.token(), http.StatusNotFound)
	open(again.token(), http.StatusOK)

	h.want(http.StatusNoContent, http.MethodDelete, fmt.Sprintf("/invitations/%d", renewed.ID), nil, h.admin, nil)
	open(again.token(), http.StatusNotFound)

	expired := h.invite(map[string]any{"email": "max@example.com"})
	if err := h.db.Model(&domain.Invitation{}).Where("id = ?", expired.ID).Update("expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	open(expired.token(), http.StatusNotFound)
	h.want(http.StatusNotFound, http.MethodPost, "/auth/invitation/accept", accept(expired.token(), ""), "", nil)
	h.invite(map[string]any{"email": "max@example.com"})

	waiting := h.invite(map[string]any{"name": "Tom"})
	settings, err := h.appSettings.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.LocalLoginDisabled = true
	if err := h.appSettings.Upsert(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	open(waiting.token(), http.StatusConflict)
	h.want(http.StatusConflict, http.MethodPost, "/invitations", map[string]any{"name": "Kim", "role": "viewer"}, h.admin, nil)
}

func TestAClosedAccountTakesEverythingWithIt(t *testing.T) {
	for name, closing := range map[string]struct {
		method string
		body   any
		status int
		keeps  bool
	}{
		"deleted":     {http.MethodDelete, nil, http.StatusNoContent, false},
		"deactivated": {http.MethodPatch, map[string]any{"active": false}, http.StatusOK, false},
		"demoted":     {http.MethodPatch, map[string]any{"role": "viewer"}, http.StatusOK, true},
	} {
		t.Run(name, func(t *testing.T) {
			h := newPeopleHub(t)
			other, login := addUser(t, h.Server, "other@example.com", domain.RoleAdmin)
			service := restricted("Photos")
			service.AllowedUsers = domain.JSONUintSlice{other.ID}
			service = addService(t, h.Server, service)
			group := &domain.ServiceGroup{Name: "Media", DefaultAccessPolicy: domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{other.ID, 77}}}
			if err := h.serviceGroups.Create(context.Background(), group); err != nil {
				t.Fatal(err)
			}
			device := &domain.Client{Name: "Phone", UserID: &other.ID, WGPublicKey: "key", WGTunnelIP: "10.42.0.7", Enabled: true}
			if err := h.clients.Create(context.Background(), device); err != nil {
				t.Fatal(err)
			}
			tokens := map[string]string{}
			for _, role := range []string{"admin", "viewer"} {
				var created struct {
					Token string `json:"token"`
				}
				h.want(http.StatusCreated, http.MethodPost, "/api-tokens", map[string]any{"name": role, "role": role}, login.Token, &created)
				tokens[role] = created.Token
			}
			var invitation sent
			h.want(http.StatusCreated, http.MethodPost, "/invitations", map[string]any{"name": "Accomplice", "role": "admin"}, login.Token, &invitation)

			h.want(closing.status, closing.method, fmt.Sprintf("/users/%d", other.ID), closing.body, h.admin, nil)

			h.want(http.StatusUnauthorized, http.MethodGet, "/services", nil, tokens["admin"], nil)
			h.want(http.StatusNotFound, http.MethodPost, "/auth/invitation/open", map[string]any{"token": invitation.token()}, "", nil)
			viewerToken, session := http.StatusUnauthorized, http.StatusUnauthorized
			if closing.keeps {
				viewerToken, session = http.StatusOK, http.StatusOK
			}
			h.want(viewerToken, http.MethodGet, "/services", nil, tokens["viewer"], nil)
			h.want(session, http.MethodGet, "/services", nil, login.Token, nil)
			if name != "deleted" {
				return
			}
			if _, err := h.clients.GetByID(context.Background(), device.ID); !errors.Is(err, store.ErrNotFound) {
				t.Errorf("the device is still there: %v", err)
			}
			after, err := h.services.GetByID(context.Background(), service.ID)
			if err != nil || len(after.AllowedUsers) != 0 {
				t.Errorf("still named: %v, %v", after.AllowedUsers, err)
			}
			policy, err := h.serviceGroups.GetByID(context.Background(), group.ID)
			if err != nil || !slices.Equal(policy.DefaultAccessPolicy.AllowedUsers, domain.JSONUintSlice{77}) {
				t.Errorf("still named in the group: %v, %v", policy.DefaultAccessPolicy.AllowedUsers, err)
			}
		})
	}
}

func TestAViewerReachesNoAdminRoute(t *testing.T) {
	h := newPeopleHub(t)
	_, viewer := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	own := []string{"/setup/", "/me", "/auth/", "/sessions", "/route-auth/", "/nodes/enroll", "/nodes/{id}/heartbeat", "/nodes/{id}/wg-bootstrap", "/nodes/{id}/tunnel-targets", "/nodes/{id}/containers"}
	checked := 0
	for route := range registeredRoutes(t, h.Server) {
		method, path, _ := strings.Cut(route, " ")
		path = strings.TrimPrefix(path, "/api/v1")
		if route == "GET /api/v1/services" || path == "/setup" || path == "/join" || path == "/client-certificates/file" || slices.ContainsFunc(own, func(prefix string) bool { return strings.HasPrefix(path, prefix) }) {
			continue
		}
		path = strings.NewReplacer("{id}", "1", "{userId}", "1", "{serviceId}", "1", "{sessionId}", "1").Replace(path)
		h.want(http.StatusForbidden, method, path, map[string]any{}, viewer.Token, nil)
		checked++
	}
	if checked < 80 {
		t.Fatalf("only %d routes checked", checked)
	}
	// The page of the first start takes this for a hub that is set up.
	h.want(http.StatusNotFound, http.MethodGet, "/setup", nil, "", nil)
}

func TestAViewerDoesNotSeeTheAddressesOfOthers(t *testing.T) {
	h := newPeopleHub(t)
	_, viewer := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
	byCode := domain.Service{Name: "Files", AccessMode: domain.AccessModeAuthenticated, AccessMethod: domain.AccessMethodEmailCode, Enabled: true}
	byCode.AccessMethodConfig = domain.JSONObject{"allowed_emails": []string{"lena@example.com", "max@example.com"}}
	addService(t, h.Server, byCode)
	byCode.Name, byCode.AccessMethodConfig = "Others", domain.JSONObject{"allowed_emails": []string{"max@example.com"}}
	addService(t, h.Server, byCode)
	body := h.want(http.StatusOK, http.MethodGet, "/services", nil, viewer.Token, nil).Body.String()
	if strings.Contains(body, "max@example.com") || strings.Contains(body, "Others") || !strings.Contains(body, "Files") {
		t.Fatal(body)
	}
}

func TestDeactivatingAgainFinishesWhatFailedBefore(t *testing.T) {
	h := newPeopleHub(t)
	other, login := addUser(t, h.Server, "other@example.com", domain.RoleAdmin)
	var created struct {
		Token string `json:"token"`
	}
	h.want(http.StatusCreated, http.MethodPost, "/api-tokens", map[string]any{"name": "script", "role": "admin"}, login.Token, &created)
	if err := h.users.UpdateColumns(context.Background(), other.ID, map[string]any{"active": false}); err != nil {
		t.Fatal(err)
	}
	h.want(http.StatusOK, http.MethodPatch, fmt.Sprintf("/users/%d", other.ID), map[string]any{"active": false}, h.admin, nil)
	h.want(http.StatusUnauthorized, http.MethodGet, "/services", nil, created.Token, nil)
}
