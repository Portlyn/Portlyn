package http

import (
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
	"portlyn/internal/webterm"
)

const (
	boxService = `"name":"box","domain_id":1,"subdomain":"box","path":"/","target_url":"ssh://10.0.0.6:22","tls_mode":"offload","access_policy":{"access_mode":"authenticated"}`
	openGroup  = `{"name":"family","default_access_policy":{"access_mode":"public"},"access_rules":[{"name":"home","action":"allow","sources":["203.0.113.7"]}]}`
)

// explained also returns what the tester says about the service.
func (c apiClient) explained(body string) (decision, text string) {
	c.t.Helper()
	var out explainResponse
	if status := c.call("POST", "/services/1/explain", body, &out); status != 200 {
		c.t.Fatal(status)
	}
	var messages []string
	for _, step := range out.Steps {
		messages = append(messages, step.Message)
	}
	return out.Decision, strings.Join(messages, "\n")
}

func TestATerminalTakesNoOtherWayIn(t *testing.T) {
	api := newRulesServer(t)
	api.server.proxy.SetTerminals(webterm.New(webterm.Options{Store: store.NewTerminalStore(api.server.db), Dial: api.server.proxy.TerminalDialer(true)}))
	var problem errorEnvelope
	for _, access := range []string{
		`"access_method":"client_cert"`,
		`"access_method_config":{"client_cert":"accepted"}`,
		`"access_method":"pin","access_method_config":{"pin":"4711"}`,
		`"access_rules":[{"action":"allow","sources":["10.0.0.0/8"]}]`,
	} {
		if status := api.call("POST", "/services", `{`+boxService+`,`+access+`}`, &problem); status != 400 {
			t.Errorf("%s: got %d", access, status)
		}
	}
	if status := api.call("POST", "/service-groups", openGroup, nil); status != 201 {
		t.Fatal(status)
	}
	if status := api.call("POST", "/services", `{`+boxService+`,"access_method_config":{"client_cert":"required"},"use_group_policy":true,"service_group_ids":[1]}`, nil); status != 201 {
		t.Fatal(status)
	}
	if status := api.call("PATCH", "/services/1", `{"access_method_config":{"client_cert":"accepted"},"access_method":"session","use_group_policy":false}`, nil); status != 400 {
		t.Errorf("a certificate instead of the sign-in: %d", status)
	}
	for path, body := range map[string]string{"/links": `{}`, "/magic-link": `{}`, "/keys": `{"name":"Phone"}`} {
		if status := api.call("POST", "/services/1"+path, body, &problem); status != 400 || problem.Error.Code != "sign_in_required" {
			t.Errorf("%s: %d %s", path, status, problem.Error.Code)
		}
	}
	if decision, text := api.explained(`{"client_ip":"203.0.113.7","service_key_id":1,"shared_link":true}`); decision == "allowed" || !strings.Contains(text, "(home) of the service group family requires login") {
		t.Errorf("%s\n%s", decision, text)
	}
	var state lockdownResponse
	if api.call("GET", "/system/lockdown", "", &state); len(state.Services) != 0 {
		t.Errorf("a lockdown says it closes %v, which never opens without an account", state.Services)
	}
}

func TestKeysAndLinksOfAServiceThatBecomesATerminal(t *testing.T) {
	api := newRulesServer(t)
	body := strings.Replace(publicService, "public", "authenticated", 1)
	if status := api.call("POST", "/services", `{`+body+`}`, nil); status != 201 {
		t.Fatal(status)
	}
	var key struct{ ID uint }
	if status := api.call("POST", "/services/1/keys", `{"name":"Phone"}`, &key); status != 201 {
		t.Fatal(status)
	}
	tester := fmt.Sprintf(`{"service_key_id":%d}`, key.ID)
	if decision, text := api.explained(tester); decision != "allowed" {
		t.Fatalf("%s\n%s", decision, text)
	}
	if status := api.call("PATCH", "/services/1", `{"target_url":"ssh://10.0.0.6:22"}`, nil); status != 200 {
		t.Fatal(status)
	}
	if decision, text := api.explained(tester); decision != "deny_service_key" {
		t.Errorf("a key: %s\n%s", decision, text)
	}
	if decision, text := api.explained(`{"shared_link":true}`); decision != "deny_unauthenticated" {
		t.Errorf("a link: %s\n%s", decision, text)
	}
	service, err := api.server.services.GetByID(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if in, err := api.server.visitAllowed(t.Context(), *service, domain.Visit{Method: domain.VisitMethodLink}, nil); in || err != nil {
		t.Errorf("a visitor by link counts as in: %t %v", in, err)
	}
}

func TestMaintenanceTakesNamedNetworks(t *testing.T) {
	api := newRulesServer(t)
	api.call("POST", "/networks", `{"name":"Home","kind":"addresses","addresses":["203.0.113.7"]}`, nil)
	settings := `"delivery":{"maintenance":{"on":true,"networks":["network:Home"]}}`
	created := strings.NewReplacer("photos", "created", `"/"`, `"/created"`).Replace(publicService)
	for _, call := range []struct {
		method, path, body string
		status             int
	}{
		{"PUT", "/services", `{` + publicService + `}`, 201},
		{"PATCH", "/services/1", `{` + settings + `}`, 200},
		{"PUT", "/services", `{` + publicService + `,` + settings + `}`, 200},
		{"POST", "/services", `{` + created + `,` + settings + `}`, 201},
	} {
		var saved json.RawMessage
		if status := api.call(call.method, call.path, call.body, &saved); status != call.status {
			t.Fatalf("%s %s: %d %s", call.method, call.path, status, saved)
		}
		if strings.Contains(call.body, "Home") && !strings.Contains(string(saved), `"networks":["network:1"]`) {
			t.Errorf("%s %s: %s", call.method, call.path, saved)
		}
	}
	var problem errorEnvelope
	if status := api.call("PATCH", "/services/1", `{"delivery":{"maintenance":{"networks":["network:Holiday"]}}}`, &problem); status != 400 {
		t.Errorf("unknown network: %d", status)
	}
	if status := api.call("DELETE", "/networks/1", "", &problem); status != 409 || problem.Error.Message != "still in use by created, photos" {
		t.Errorf("delete while in use: %d %s", status, problem.Error.Message)
	}
	if decision, text := api.explained(`{"client_ip":"203.0.113.7"}`); decision != "allowed" || !strings.Contains(text, "this network can still get in") {
		t.Errorf("from home: %s\n%s", decision, text)
	}
}

// The tester has to name the same reason as TestEveryWayInPassesTheSameChecks.
func TestExplainKeepsTheOrderOfTheProxy(t *testing.T) {
	api := newRulesServer(t)
	if status := api.call("POST", "/services", `{`+publicService+`}`, nil); status != 201 {
		t.Fatal(status)
	}
	if _, _, err := api.server.lockdown.Set(t.Context(), true, "test"); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ change, want string }{
		{`{}`, "deny_unauthenticated"},
		{`{"access_rules":[{"action":"deny"}]}`, "deny_access_rule"},
		{`{"delivery":{"maintenance":{"on":true}}}`, "deny_maintenance"},
		{`{"enabled":false}`, "deny_paused"},
		{`{"ip_blocklist":["203.0.113.7"]}`, "deny_blocklist"},
	} {
		if status := api.call("PATCH", "/services/1", step.change, nil); status != 200 {
			t.Fatalf("%s: %d", step.change, status)
		}
		if decision, text := api.explained(`{"client_ip":"203.0.113.7"}`); decision != step.want {
			t.Errorf("%s: %s\n%s", step.change, decision, text)
		}
	}
}

func TestALabelCannotKeepAServiceOpen(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	public := []string{"host", "who.example.com", "access", "public"}
	h.report(labelled("whoami", "172.17.0.2", public...))
	if service := h.all()[0]; service.StaysOpen || !opensWithoutAccount(service) {
		t.Fatalf("%+v", service)
	}
	h.report(labelled("whoami", "172.17.0.2", append(slices.Clone(public), "stays_open", "true")...))
	if service := h.all()[0]; service.StaysOpen || service.Enabled {
		t.Fatalf("an unknown label is passed over: %+v", service)
	}
}

func TestALabelReplacesTheCertificateOfAService(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com"))
	service := h.all()[0]
	if code := h.patch(fmt.Sprintf("/api/v1/services/%d", service.ID), `{"access_method_config":{"client_cert":"accepted"}}`); code != 200 {
		t.Fatal(code)
	}
	if !opensWithoutAccount(h.all()[0]) {
		t.Fatal("the certificate does not count")
	}
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com", "access", "account"))
	if opensWithoutAccount(h.all()[0]) {
		t.Fatal("the label asks for an account, a certificate still replaces it")
	}
}

func TestTheWWWNameLeadsOnDuringALockdown(t *testing.T) {
	api := newRulesServer(t)
	api.server.proxy = proxy.NewManager(store.NewRoutingStore(api.server.db), nil, nil, api.server.auth, nil, nil, nil, proxy.ManagerOptions{
		Limits: api.server.limits(), Lockdown: api.server.lockdown, ServiceDeploymentStore: api.server.services, LocalCacheTTL: time.Nanosecond,
	})
	if status := api.call("POST", "/services", `{`+publicService+`}`, nil); status != 201 {
		t.Fatal(status)
	}
	if status := api.call("PATCH", "/domains/1", `{"www_redirect":"to_bare"}`, nil); status != 200 {
		t.Fatal(status)
	}
	if _, _, err := api.server.lockdown.Set(t.Context(), true, "test"); err != nil {
		t.Fatal(err)
	}
	visit := func(address string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(stdhttp.MethodGet, address, nil)
		req.RemoteAddr = "203.0.113.7:4711"
		rec := httptest.NewRecorder()
		api.server.ProxyHandler().ServeHTTP(rec, req)
		return rec
	}
	if rec := visit("http://www.example.com/a"); rec.Code != stdhttp.StatusPermanentRedirect || rec.Header().Get("Location") != "http://example.com/a" {
		t.Errorf("www: %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := visit("http://example.com/a"); rec.Code != stdhttp.StatusUnauthorized {
		t.Errorf("the service itself: %d", rec.Code)
	}
	if status := api.call("PATCH", "/domains/1", `{"ip_blocklist":["203.0.113.7"]}`, nil); status != 200 {
		t.Fatal(status)
	}
	if rec := visit("http://www.example.com/a"); rec.Code != stdhttp.StatusForbidden {
		t.Errorf("a blocked visitor: %d", rec.Code)
	}
}
