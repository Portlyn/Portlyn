package http

import (
	"context"
	"slices"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

func TestLockdownThroughTheAPI(t *testing.T) {
	api := newRulesServer(t)
	for path, body := range map[string]string{
		"/services":      `{` + publicService + `}`,
		"/port-forwards": `{"name":"game","protocol":"tcp","listen_port":25565,"target_host":"10.0.0.5"}`,
	} {
		if status := api.call("POST", path, body, nil); status != 201 {
			t.Fatalf("%s: %d", path, status)
		}
	}
	other := strings.NewReplacer("photos", "status", `"/"`, `"/status"`).Replace(publicService)
	if status := api.call("POST", "/services", `{`+other+`,"stays_open":true}`, nil); status != 201 {
		t.Fatal(status)
	}

	var state lockdownResponse
	api.call("GET", "/system/lockdown", "", &state)
	if state.Active || !slices.Equal(state.Services, []string{"photos"}) || !slices.Equal(state.Ports, []string{"game"}) || !slices.Equal(state.StaysOpen, []string{"status"}) {
		t.Fatalf("got %+v", state)
	}
	if bridge := requestSessionBridge(t, api.server, api.token, "example.com"); bridge.Code != 403 {
		t.Fatalf("a public service needs no session, got %d", bridge.Code)
	}

	if status := api.call("PUT", "/system/lockdown", `{"active":true}`, &state); status != 200 || !state.Active || state.ChangedBy != "rules@example.com" {
		t.Fatalf("got %d %+v", status, state)
	}
	if bridge := requestSessionBridge(t, api.server, api.token, "example.com"); bridge.Code != 200 {
		t.Errorf("people with an account cannot sign in, got %d", bridge.Code)
	}
	var ports []portForwardResponse
	if api.call("GET", "/port-forwards", "", &ports); ports[0].Status.State != "lockdown" {
		t.Errorf("the port is %q", ports[0].Status.State)
	}
	var problem errorEnvelope
	if status := api.call("POST", "/services/1/magic-link", `{}`, &problem); status != 409 || problem.Error.Code != "lockdown" {
		t.Errorf("a link was made, got %d", status)
	}
	if status := api.call("PUT", "/system/lockdown", `{}`, nil); status != 400 {
		t.Errorf("without a state: got %d", status)
	}
	if status := api.call("PUT", "/system/lockdown", `{"active":false}`, &state); status != 200 || state.Active {
		t.Errorf("got %d %+v", status, state)
	}
}

func TestPINDoesNotCountDuringALockdown(t *testing.T) {
	api := newRulesServer(t)
	body := strings.Replace(publicService, "public", "authenticated", 1) + `,"access_method":"pin","access_method_config":{"pin":"4711"}`
	if status := api.call("POST", "/services", `{`+body+`}`, nil); status != 201 {
		t.Fatal(status)
	}
	enter := func() int { return api.call("POST", "/route-auth/pin", `{"service_id":1,"pin":"4711"}`, nil) }
	method := func() string {
		var service routeAuthServiceResponse
		api.call("GET", "/route-auth/service/1", "", &service)
		return service.AccessMethod
	}
	if got := enter(); got != 200 || method() != "pin" {
		t.Fatalf("before: got %d, %s", got, method())
	}
	api.call("PUT", "/system/lockdown", `{"active":true}`, nil)
	if got := enter(); got != 400 || method() != "session" {
		t.Errorf("during: got %d, %s", got, method())
	}
}

func TestExplainKnowsRulesOfTheGroupAndLockdown(t *testing.T) {
	api := newRulesServer(t)
	api.call("POST", "/networks", `{"name":"Home","kind":"addresses","addresses":["203.0.113.7"]}`, nil)
	rules := `[{"name":"from home","action":"allow","sources":["network:Home"]},{"name":"only read","action":"deny","methods":["POST"]}]`
	if status := api.call("POST", "/service-groups", `{"name":"family","default_access_policy":{"access_mode":"authenticated"},"access_rules":`+rules+`}`, nil); status != 201 {
		t.Fatal(status)
	}
	if status := api.call("POST", "/services", `{`+publicService+`,"use_group_policy":true,"service_group_ids":[1]}`, nil); status != 201 {
		t.Fatal(status)
	}
	explain := func(ip, method string) (explainResponse, string) {
		var out explainResponse
		if status := api.call("POST", "/services/1/explain", `{"client_ip":"`+ip+`","method":"`+method+`"}`, &out); status != 200 {
			t.Fatal(status)
		}
		var text []string
		for _, step := range out.Steps {
			text = append(text, step.Message)
		}
		return out, strings.Join(text, "\n")
	}
	if out, text := explain("203.0.113.7", "GET"); out.Decision != "allowed" || !strings.Contains(text, "belongs to Home") || !strings.Contains(text, "Rule #1 (from home) of the service group family") {
		t.Errorf("from home: %s\n%s", out.Decision, text)
	}
	if out, _ := explain("198.51.100.1", "post"); out.Decision != "deny_access_rule" {
		t.Errorf("writing from elsewhere: %s", out.Decision)
	}
	if out, _ := explain("198.51.100.1", ""); out.Decision != "deny_unauthenticated" {
		t.Errorf("reading from elsewhere: %s", out.Decision)
	}
	if _, _, err := api.server.lockdown.Set(context.Background(), true, "test"); err != nil {
		t.Fatal(err)
	}
	if out, text := explain("203.0.113.7", "GET"); out.Decision != "deny_unauthenticated" || !strings.Contains(text, "lockdown") {
		t.Errorf("during a lockdown: %s\n%s", out.Decision, text)
	}
}

func TestRestrictedServiceStaysRestrictedDuringALockdown(t *testing.T) {
	api := newRulesServer(t)
	if _, _, err := api.server.lockdown.Set(context.Background(), true, "test"); err != nil {
		t.Fatal(err)
	}
	terms, _ := api.server.termsNow(domain.Service{AccessMode: domain.AccessModeRestricted, AllowedGroups: domain.JSONUintSlice{4}})
	if terms.Policy.AccessMode != domain.AccessModeRestricted || len(terms.Policy.AllowedGroups) != 1 {
		t.Fatalf("got %+v", terms.Policy)
	}
}
