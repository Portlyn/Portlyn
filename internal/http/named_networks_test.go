package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/lockdown"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

type apiClient struct {
	t      *testing.T
	server *Server
	token  string
}

func (c apiClient) call(method, path, body string, out any) int {
	c.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	csrf := mustIssueCSRFToken(c.t, c.server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	c.server.Router().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			c.t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec.Code
}

// newRulesServer has a proxy and a lockdown switch, so services can be saved.
func newRulesServer(t *testing.T, mutate ...func(*config.Config)) apiClient {
	t.Helper()
	server, cleanup := newIntegrationServer(t, mutate...)
	t.Cleanup(cleanup)
	logger := slog.New(slog.DiscardHandler)
	lock, err := lockdown.New(context.Background(), store.NewLockdownStore(server.db), logger)
	if err != nil {
		t.Fatal(err)
	}
	server.SetAccessControl(server.networks, lock)
	server.proxy = proxy.NewManager(store.NewRoutingStore(server.db), nil, nil, server.auth, nil, nil, nil, proxy.ManagerOptions{
		Limits: server.limits(), Lockdown: lock, ServiceDeploymentStore: server.services,
	})
	if err := server.domains.Create(context.Background(), &domain.Domain{Name: "example.com", Type: "root"}); err != nil {
		t.Fatal(err)
	}
	return apiClient{t, server, loginAsAdmin(t, server, "rules@example.com", "StrongPass123!")}
}

const publicService = `"name":"photos","domain_id":1,"path":"/","target_url":"http://10.0.0.5:8080","tls_mode":"offload","access_policy":{"access_mode":"public"}`

func TestNamedNetworksCanBeUsedInEveryList(t *testing.T) {
	api := newRulesServer(t)
	var office namedNetworkResponse
	if status := api.call("POST", "/networks", `{"name":"Office","kind":"addresses","addresses":["203.0.113.77/24","2001:db8::1"]}`, &office); status != 201 {
		t.Fatalf("create: %d", status)
	}
	if strings.Join(office.Addresses, " ") != "203.0.113.0/24 2001:db8::1" || len(office.Current) != 2 {
		t.Fatalf("got %+v", office)
	}
	var service, group, port, zone map[string]any
	for _, call := range []struct {
		method, path, body string
		status             int
		out                *map[string]any
	}{
		{"POST", "/services", `{` + publicService + `,"ip_allowlist":["network:office"],"access_rules":[{"action":"deny","sources":["!network:Office"]}]}`, 201, &service},
		{"POST", "/service-groups", `{"name":"family","default_access_policy":{"access_mode":"public"},"access_rules":[{"action":"allow","sources":["network:1"],"methods":["get"]}]}`, 201, &group},
		{"POST", "/port-forwards", `{"name":"game","protocol":"tcp","listen_port":25565,"target_host":"10.0.0.5","ip_blocklist":["network:Office"]}`, 201, &port},
		{"PUT", "/domains", `{"name":"example.org","type":"root","ip_blocklist":["network:Office"]}`, 201, &zone},
		{"PUT", "/domains", `{"name":"example.org","type":"root","ip_allowlist":["network:Office"]}`, 200, &zone},
		{"PATCH", "/domains/1", `{"ip_allowlist":["network:Office"]}`, 200, &zone},
	} {
		if status := api.call(call.method, call.path, call.body, call.out); status != call.status {
			t.Fatalf("%s: %d %v", call.path, status, *call.out)
		}
		if saved, _ := json.Marshal(*call.out); !strings.Contains(string(saved), `network:1"`) || strings.Contains(strings.ToLower(string(saved)), "network:office") {
			t.Errorf("%s: %s", call.path, saved)
		}
	}
	if rules, _ := json.Marshal(group["access_rules"]); !strings.Contains(string(rules), `"methods":["GET"]`) {
		t.Errorf("rules of the group: %s", rules)
	}

	var problem errorEnvelope
	if status := api.call("DELETE", "/networks/1", "", &problem); status != 409 || problem.Error.Message != "still in use by photos, game, example.com, example.org, family" {
		t.Fatalf("delete while in use: %d %s", status, problem.Error.Message)
	}
	if status := api.call("PATCH", "/services/1", `{"ip_allowlist":["network:Holiday"]}`, &problem); status != 400 || !strings.Contains(problem.Error.Message, "Holiday") {
		t.Fatalf("unknown network: %d %s", status, problem.Error.Message)
	}

	if status := api.call("PUT", "/domains", `{"name":"example.org","type":"root","ip_allowlist":["10.0.0.300"]}`, &problem); status != 400 {
		t.Fatalf("broken address through PUT: %d", status)
	}
	if status := api.call("PATCH", "/networks/1", `{"name":"Work","kind":"addresses","addresses":["198.51.100.4"]}`, &office); status != 200 {
		t.Fatalf("rename: %d", status)
	}
	var check struct{ Refused string }
	api.call("POST", "/geo/check", `{"ip_allowlist":["network:1"]}`, &check)
	if check.Refused != "network_not_allowed" {
		t.Errorf("own address outside of the network: %q", check.Refused)
	}
}

func TestNamedNetworkIsChecked(t *testing.T) {
	api := newRulesServer(t)
	if status := api.call("POST", "/networks", `{"name":"Home","kind":"addresses","addresses":["10.0.0.0/8"]}`, nil); status != 201 {
		t.Fatal(status)
	}
	for body, want := range map[string]int{
		`{"name":"home","kind":"addresses","addresses":["10.0.0.0/8"]}`: 409,
		`{"name":"Empty","kind":"addresses"}`:                           400,
		`{"name":"Bad","kind":"addresses","addresses":["10.0.0.0/99"]}`: 400,
		`{"name":"Loop","kind":"addresses","addresses":["network:1"]}`:  400,
		`{"name":"12","kind":"devices"}`:                                400,
		`{"name":"Node","kind":"node"}`:                                 400,
		`{"name":"Node","kind":"node","node_id":9}`:                     404,
		`{"name":"Other","kind":"country"}`:                             400,
	} {
		if status := api.call("POST", "/networks", body, nil); status != want {
			t.Errorf("%s: got %d, want %d", body, status, want)
		}
	}
}

func TestNamedNetworkFollowsItsNode(t *testing.T) {
	api := newRulesServer(t, func(cfg *config.Config) {
		cfg.TrustedProxyCIDRs = []string{"127.0.0.0/8"}
		cfg.NodeHeartbeatAuthFailRateLimit = 100
	})
	node := &domain.Node{Name: "nas", HeartbeatAuthMode: "token", HeartbeatTokenHash: hashOpaqueToken("NODETOKEN")}
	if err := api.server.nodes.Create(context.Background(), node); err != nil {
		t.Fatal(err)
	}
	var home namedNetworkResponse
	if status := api.call("POST", "/networks", fmt.Sprintf(`{"name":"Home","kind":"node","node_id":%d}`, node.ID), &home); status != 201 || len(home.Current) != 0 {
		t.Fatalf("got %d %+v", status, home)
	}
	heartbeat := func(token, query string, header map[string]string) {
		t.Helper()
		req := httptest.NewRequest("POST", fmt.Sprintf("/api/v1/nodes/%d/heartbeat%s", node.ID, query), strings.NewReader(`{}`))
		req.RemoteAddr = "127.0.0.1:4711"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		for name, value := range header {
			req.Header.Set(name, value)
		}
		api.server.Router().ServeHTTP(httptest.NewRecorder(), req)
		if err := api.server.networks.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	at := func(address string) bool { return api.server.networks.Contains(home.ID, netip.MustParseAddr(address)) }

	heartbeat("NODETOKEN", "", map[string]string{"X-Forwarded-For": "203.0.113.7"})
	heartbeat("NODETOKEN", "", map[string]string{"X-Forwarded-For": "2001:db8:1:2:3::4"})
	if !at("203.0.113.7") || at("203.0.113.8") || !at("2001:db8:1:2::9") || at("2001:db8:1:3::9") {
		t.Fatalf("got %v", api.server.networks.Prefixes(home.ID))
	}
	heartbeat("NODETOKEN", "?shared_address=1", map[string]string{"X-Forwarded-For": "203.0.113.8"})
	if at("203.0.113.7") || !at("203.0.113.8") {
		t.Fatalf("after a change of the address: %v", api.server.networks.Prefixes(home.ID))
	}
	var items []namedNetworkResponse
	if api.call("GET", "/networks", "", &items); len(items) != 1 || !items[0].SharedAddress || items[0].NodeName != "nas" {
		t.Fatalf("got %+v", items)
	}

	for name, attempt := range map[string]func(){
		"a wrong token": func() { heartbeat("WRONG", "", map[string]string{"X-Forwarded-For": "198.51.100.1"}) },
		"a proxy in between": func() {
			heartbeat("NODETOKEN", "", map[string]string{"X-Forwarded-For": "198.51.100.1", "X-Portlyn-Unknown-Client": "1"})
		},
		"a node in the own network": func() { heartbeat("NODETOKEN", "", map[string]string{"X-Forwarded-For": "192.168.1.9"}) },
	} {
		if attempt(); at("198.51.100.1") || at("192.168.1.9") || !at("203.0.113.8") {
			t.Errorf("%s moved the network to %v", name, api.server.networks.Prefixes(home.ID))
		}
	}
	if status := api.call("DELETE", fmt.Sprintf("/nodes/%d", node.ID), "", nil); status != 409 {
		t.Errorf("a node with a network was deleted, got %d", status)
	}
}

func TestEmergencyAccessFromANamedNetwork(t *testing.T) {
	api := newRulesServer(t, func(cfg *config.Config) { cfg.BreakGlassAllowCIDRs = []string{"network:Home"} })
	from := func(address string) bool {
		req := httptest.NewRequest("POST", "/api/v1/auth/break-glass/login", nil)
		req.RemoteAddr = address
		return api.server.breakGlassAllowedSource(req)
	}
	if from("203.0.113.7:1") {
		t.Fatal("open without the network")
	}
	api.call("POST", "/networks", `{"name":"Home","kind":"addresses","addresses":["203.0.113.7"]}`, nil)
	if !from("203.0.113.7:1") || from("203.0.113.8:1") {
		t.Fatal("the named network does not decide")
	}
}

func TestRulesWithCountriesNeedTheDatabase(t *testing.T) {
	api := newRulesServer(t)
	rules := `"access_rules":[{"action":"deny","sources":["!country:DE"]}]`
	var problem errorEnvelope
	if status := api.call("POST", "/services", `{`+publicService+`,`+rules+`}`, &problem); status != 409 || problem.Error.Code != "country_database_off" {
		t.Errorf("service: %d %s", status, problem.Error.Code)
	}
	if status := api.call("POST", "/service-groups", `{"name":"family","default_access_policy":{"access_mode":"public"},`+rules+`}`, &problem); status != 409 || problem.Error.Code != "country_database_off" {
		t.Errorf("group: %d %s", status, problem.Error.Code)
	}
}
