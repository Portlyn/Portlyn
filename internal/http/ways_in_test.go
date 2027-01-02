package http

import (
	"strings"
	"testing"
	"time"
)

func (c apiClient) explain(body string) (decision string, steps string) {
	c.t.Helper()
	var out explainResponse
	if status := c.call("POST", "/services/1/explain", body, &out); status != 200 {
		c.t.Fatal(status)
	}
	var names []string
	for _, step := range out.Steps {
		names = append(names, step.Name)
	}
	return out.Decision, strings.Join(names, " ")
}

func TestExplainFollowsTheOrderOfTheProxy(t *testing.T) {
	api := newRulesServer(t)
	now := time.Now().UTC()
	open, closed := now.Format(time.RFC3339), now.Add(12*time.Hour).Format(time.RFC3339)
	body := strings.Replace(publicService, "public", "authenticated", 1) + `,"access_method_config":{"client_cert":"accepted"}` +
		`,"ip_blocklist":["198.51.100.0/24"],"access_rules":[{"name":"","action":"deny","methods":["DELETE"]}]` +
		`,"access_windows":[{"start_time":"` + now.Add(-time.Hour).Format("15:04") + `","end_time":"` + now.Add(time.Hour).Format("15:04") + `","timezone":"UTC"}]`
	if status := api.call("POST", "/services", `{`+body+`}`, nil); status != 201 {
		t.Fatal(status)
	}
	if status := api.call("POST", "/services/1/keys", `{"name":"Phone","methods":["GET","DELETE"],"paths":["/api"]}`, nil); status != 201 {
		t.Fatal(status)
	}
	const before = "service_deployed ip_blocklist access_rules access_window client_certificate "
	for name, tc := range map[string]struct{ body, decision, steps string }{
		"nothing":             {`"path":"/api","time":"` + open + `"`, "deny_unauthenticated", before + "access_mode user_resolved"},
		"a key":               {`"path":"/api/1","service_key_id":1,"time":"` + open + `"`, "allowed", before + "service_key"},
		"a key elsewhere":     {`"path":"/","service_key_id":1,"time":"` + open + `"`, "deny_service_key", before + "service_key"},
		"an unknown key":      {`"path":"/api","service_key_id":7,"time":"` + open + `"`, "deny_service_key", before + "service_key"},
		"a key against rules": {`"path":"/api","method":"DELETE","service_key_id":1,"time":"` + closed + `"`, "deny_access_rule", "service_deployed ip_blocklist access_rules access_window"},
		"a key too late":      {`"path":"/api","service_key_id":1,"time":"` + closed + `"`, "deny_access_window", before + "service_key"},
		"a link":              {`"shared_link":true,"time":"` + open + `"`, "allowed", before + "shared_link"},
		"a link too late":     {`"shared_link":true,"time":"` + closed + `"`, "deny_access_window", before + "shared_link"},
	} {
		if decision, steps := api.explain(`{"client_ip":"203.0.113.7",` + tc.body + `}`); decision != tc.decision || steps != tc.steps {
			t.Errorf("%s: %s, %s", name, decision, steps)
		}
	}
	if decision, _ := api.explain(`{"client_ip":"198.51.100.1","path":"/api","method":"DELETE","service_key_id":1,"time":"` + closed + `"}`); decision != "deny_blocklist" {
		t.Errorf("a blocked network: %s", decision)
	}

	api.call("PUT", "/system/lockdown", `{"active":true}`, nil)
	const during = "service_deployed ip_blocklist lockdown access_rules access_window "
	if decision, steps := api.explain(`{"client_ip":"203.0.113.7","path":"/api","service_key_id":1}`); decision != "deny_service_key" || steps != during+"service_key" {
		t.Errorf("a key during a lockdown: %s, %s", decision, steps)
	}
	if decision, steps := api.explain(`{"client_ip":"203.0.113.7","shared_link":true}`); decision != "deny_unauthenticated" || steps != during+"shared_link access_mode user_resolved" {
		t.Errorf("a link during a lockdown: %s, %s", decision, steps)
	}
	if decision, _ := api.explain(`{"client_ip":"203.0.113.7","user_email":"rules@example.com"}`); decision != "allowed" {
		t.Errorf("an account during a lockdown: %s", decision)
	}
}

func TestExplainKnowsWhatReplacesACertificate(t *testing.T) {
	api := newRulesServer(t)
	body := strings.Replace(publicService, "public", "authenticated", 1)
	if status := api.call("POST", "/services", `{`+body+`,"access_method":"client_cert"}`, nil); status != 201 {
		t.Fatal(status)
	}
	if status := api.call("POST", "/services/1/keys", `{"name":"Phone"}`, nil); status != 201 {
		t.Fatal(status)
	}
	check := func(when string, want map[string]string) {
		t.Helper()
		for body, decision := range want {
			if got, _ := api.explain(body); got != decision {
				t.Errorf("%s, %s: %s", when, body, got)
			}
		}
	}
	check("only", map[string]string{`{"service_key_id":1}`: "deny_client_certificate", `{"shared_link":true}`: "allowed"})
	api.call("PUT", "/system/lockdown", `{"active":true}`, nil)
	check("during a lockdown", map[string]string{`{"shared_link":true}`: "deny_client_certificate", `{"user_email":"rules@example.com"}`: "deny_client_certificate"})
	api.call("PUT", "/system/lockdown", `{"active":false}`, nil)
	if status := api.call("PATCH", "/services/1", `{"access_method":"session","access_method_config":{"client_cert":"required"}}`, nil); status != 200 {
		t.Fatal(status)
	}
	check("required", map[string]string{`{"service_key_id":1}`: "deny_client_certificate", `{"shared_link":true}`: "deny_client_certificate"})
}

func TestThingsCanBeEndedDuringALockdown(t *testing.T) {
	api := newRulesServer(t)
	if status := api.call("POST", "/services", `{`+publicService+`}`, nil); status != 201 {
		t.Fatal(status)
	}
	for _, path := range []string{"/services/1/links", "/services/1/keys"} {
		if status := api.call("POST", path, `{"name":"Lena"}`, nil); status != 201 {
			t.Fatalf("%s: %d", path, status)
		}
	}
	api.call("PUT", "/system/lockdown", `{"active":true}`, nil)
	for _, path := range []string{"/services/1/links", "/services/1/magic-link"} {
		if status := api.call("POST", path, `{}`, nil); status != 409 {
			t.Errorf("%s: a new link during a lockdown: %d", path, status)
		}
	}
	for _, path := range []string{"/services/1/links/1", "/services/1/keys/1"} {
		if status := api.call("DELETE", path, "", nil); status != 204 {
			t.Errorf("%s: %d", path, status)
		}
	}
}
