package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/setup"
	"portlyn/internal/store"
)

const wholeSetup = `
settings:
  auth_brand_name: Home
  smtp_password: { env: TEST_SETUP_SMTP }
  alert_emails: [ops@example.com]
  tunnel_server_endpoint: vpn.example.com
  tunnel_dns_enabled: true
  tunnel_dns_resolver: 192.168.1.53
  devices_per_person: 3
  request_log_enabled: false
  request_log_days: 30
  request_log_addresses: short
  traffic_limit_gb: 500
  redirect_http_to_https: true
  acme_email: certs@example.com
  public_addresses: [203.0.113.5]
nodes:
  - name: nas
    description: In the basement
users:
  - email: Anna@Example.com
    password: a-first-password
    role: admin
  - email: ben@example.com
groups:
  - name: family
    members: [anna@example.com, ben@example.com, later@example.com]
dns_providers:
  - name: cf
    type: cloudflare
    config:
      api_token: { env: TEST_SETUP_TOKEN }
domains:
  - name: example.com
    type: root
    dns_provider: cf
service_groups:
  - name: all
    default_access_policy:
      access_mode: restricted
      allowed_service_groups: [media]
  - name: media
    default_access_policy:
      access_mode: restricted
      allowed_groups: [family]
services:
  - name: Films
    domain: example.com
    subdomain: films
    target_url: http://10.0.0.5:8096
    node: nas
    service_groups: [media]
    use_group_policy: true
    ip_allowlist: [10.0.0.0/8]
    devices_only: true
    device_sign_in_disabled: true
  - name: Notes
    domain: example.com
    subdomain: notes
    target_url: http://10.0.0.6:3000
    enabled: false
    access_policy:
      access_mode: public
    access_method: pin
    access_method_config:
      pin: { env: TEST_SETUP_PIN }
      hint: On the fridge
ports:
  - name: Game
    protocol: udp
    listen_port: 25565
    target_host: 10.0.0.7
    node: nas
`

func newSetupTestServer(t *testing.T, mutate ...func(*config.Config)) *Server {
	t.Helper()
	server, cleanup := newIntegrationServer(t, mutate...)
	t.Cleanup(cleanup)
	server.proxy = proxy.NewManager(store.NewRoutingStore(server.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(),
		server.auth, server.audit, server.logger, nil, proxy.ManagerOptions{ServiceDeploymentStore: server.services})
	server.exposureReports = store.NewExposureReportStore(server.db)
	server.lookupHost = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	owner := &domain.User{Email: "owner@example.com", Role: domain.RoleAdmin, Active: true, AuthProvider: domain.AuthProviderLocal}
	if _, err := server.users.GetByEmail(context.Background(), owner.Email); err != nil {
		if err := server.users.Create(context.Background(), owner); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TEST_SETUP_SMTP", "mail-secret")
	t.Setenv("TEST_SETUP_TOKEN", "dns-secret")
	t.Setenv("TEST_SETUP_PIN", "2468")
	return server
}

func parseSetup(t *testing.T, text string) *setup.File {
	t.Helper()
	file, err := setup.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Resolve(); err != nil {
		t.Fatal(err)
	}
	return file
}

func applySetup(t *testing.T, server *Server, text string, opts SetupOptions) *SetupResult {
	t.Helper()
	result, err := server.ApplySetup(context.Background(), parseSetup(t, text), opts)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return result
}

func setupWords(result *SetupResult) string {
	var out strings.Builder
	for _, change := range result.Changes {
		out.WriteString(change.Words())
	}
	return out.String()
}

func setupCall(t *testing.T, server *Server, token, method, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	csrf := mustIssueCSRFToken(t, server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func itoa(id uint) string { return strconv.FormatUint(uint64(id), 10) }

func TestSetupRoundTrip(t *testing.T) {
	ctx := context.Background()
	server := newSetupTestServer(t)

	dry := applySetup(t, server, wholeSetup, SetupOptions{DryRun: true})
	if dry.Applied || len(dry.Changes) == 0 {
		t.Fatalf("dry run: %+v", dry)
	}
	if words := setupWords(dry); !strings.Contains(words, "  access_policy.access_mode: public\n") {
		t.Fatalf("a new entry has nothing to compare with:\n%s", words)
	}
	if count, _ := server.services.Count(ctx); count != 0 {
		t.Fatal("a dry run must not store anything")
	}

	result := applySetup(t, server, wholeSetup, SetupOptions{})
	if !result.Applied || setupWords(result) != setupWords(dry) {
		t.Fatalf("the dry run said\n%s\nbut it did\n%s", setupWords(dry), setupWords(result))
	}
	if words := setupWords(result); strings.Contains(words, "secret-") || strings.Contains(words, "2468") || strings.Contains(words, "dns-secret") || strings.Contains(words, "mail-secret") {
		t.Fatalf("a secret is in the answer:\n%s", words)
	}
	if !slices.ContainsFunc(result.Notes, func(note string) bool { return strings.Contains(note, "later@example.com is not a user yet") }) {
		t.Fatalf("notes: %v", result.Notes)
	}
	services, _ := server.services.List(ctx)
	if len(services) != 2 || services[0].Node == nil || services[0].Node.Name != "nas" || len(services[0].ServiceGroups) != 1 || services[1].Enabled {
		t.Fatalf("services: %+v", services)
	}
	providers, _ := server.dnsProviders.List(ctx)
	if stored, err := server.dataDecryptJSON(providers[0].ConfigEncrypted); err != nil || stored["api_token"] != "dns-secret" {
		t.Fatalf("dns config %v, %v", stored, err)
	}

	again := applySetup(t, server, wholeSetup, SetupOptions{})
	if again.Applied || len(again.Changes) != 0 {
		t.Fatalf("the same file changed something:\n%s", setupWords(again))
	}

	exported, err := server.ExportSetup(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"dns-secret", "mail-secret", "2468", "a-first-password"} {
		if strings.Contains(string(exported), secret) {
			t.Fatalf("the export has the secret %q:\n%s", secret, exported)
		}
	}
	for _, want := range []string{"api_token: {env: CF_API_TOKEN}", "pin: {env: NOTES_PIN}", "smtp_password: {env: SMTP_PASSWORD}", "allowed_groups:", "- family", "enabled: false",
		"dns_provider: cf", "devices_only: true", "device_sign_in_disabled: true", "devices_per_person: 3", "tunnel_dns_enabled: true",
		"tunnel_dns_resolver: 192.168.1.53", "request_log_enabled: false", "request_log_days: 30", "request_log_addresses: short", "traffic_limit_gb: 500",
		"redirect_http_to_https: true", "acme_email: certs@example.com", "- 203.0.113.5"} {
		if !strings.Contains(string(exported), want) {
			t.Fatalf("the export misses %q:\n%s", want, exported)
		}
	}
	for _, unwanted := range []string{"tls_mode", "pass_host_header", "_id", "path: /"} {
		if strings.Contains(string(exported), unwanted) {
			t.Fatalf("the export has the default %q:\n%s", unwanted, exported)
		}
	}
	// None of the variables is set, but the hub already has these secrets.
	same := applySetup(t, server, string(exported), SetupOptions{})
	if len(same.Changes) != 0 {
		t.Fatalf("the export changes the hub it is from:\n%s\n%s", setupWords(same), exported)
	}

	other := newSetupTestServer(t)
	t.Setenv("CF_API_TOKEN", "dns-secret")
	t.Setenv("NOTES_PIN", "2468")
	t.Setenv("SMTP_PASSWORD", "mail-secret")
	applySetup(t, other, string(exported), SetupOptions{})
	copied, err := other.ExportSetup(ctx, 0)
	if err != nil || string(copied) != string(exported) {
		t.Fatalf("the copy differs (%v):\n%s\n%s", err, exported, copied)
	}

	single, err := server.ExportSetup(ctx, services[0].ID)
	if err != nil || strings.Contains(string(single), "Notes") || strings.Contains(string(single), "settings:") || !strings.Contains(string(single), "Films") {
		t.Fatalf("export of one service: %v\n%s", err, single)
	}
}

func TestSetupIsAppliedCompletelyOrNotAtAll(t *testing.T) {
	server := newSetupTestServer(t)
	_, err := server.ApplySetup(context.Background(), parseSetup(t, `
domains:
  - name: example.com
dns_providers:
  - name: one
    type: cloudflare
    config: { api_token: { env: TEST_SETUP_NOT_THERE } }
  - name: two
    type: hetzner
    config: { dns_api_token: { file: /nowhere/token } }
services:
  - name: Bad target
    domain: example.com
    target_url: http://169.254.169.254/
  - name: Typo
    domain: example.com
    subdomain: typo
    target_url: http://10.0.0.1
    targt: x
  - name: Lost
    domain: missing.example
    target_url: http://10.0.0.1
`), SetupOptions{})
	if err == nil {
		t.Fatal("expected problems")
	}
	for _, want := range []string{
		"DNS provider one: config.api_token: TEST_SETUP_NOT_THERE is not set",
		"DNS provider two: config.dns_api_token: /nowhere/token does not exist",
		"service Bad target: target_url host is blocked",
		`service Typo: unknown field "targt"`,
		`service Lost: domain "missing.example" does not exist`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing %q in:\n%s", want, err)
		}
	}
	if count, _ := server.domains.Count(context.Background()); count != 0 {
		t.Fatal("a part of the file was stored")
	}
}

func TestSetupChangesInWordsAndPrune(t *testing.T) {
	ctx := context.Background()
	server := newSetupTestServer(t)
	applySetup(t, server, wholeSetup, SetupOptions{})
	t.Setenv("TEST_SETUP_PIN", "1357")
	const changed = `
services:
  - name: Movies
    domain: example.com
    subdomain: films
    target_url: http://10.0.0.9:8096
  - name: Notes
    domain: example.com
    subdomain: notes
    target_url: http://10.0.0.6:3000
    access_policy: { access_mode: public }
    access_method: pin
    access_method_config: { pin: { env: TEST_SETUP_PIN } }
`
	words := setupWords(applySetup(t, server, changed, SetupOptions{}))
	for _, want := range []string{
		"change service Movies\n", "  name: Movies instead of Films\n", "  target_url: http://10.0.0.9:8096 instead of http://10.0.0.5:8096\n",
		"  ip_allowlist: no longer 10.0.0.0/8\n", "  node: no longer nas\n", "  service_groups: no longer media\n",
		"  enabled: on", "  access_method_config.pin: new secret\n", "  access_method_config.hint: no longer On the fridge\n",
	} {
		if !strings.Contains(words, want) {
			t.Errorf("missing %q in:\n%s", want, words)
		}
	}
	const one = `
services:
  - name: Notes
    domain: example.com
    subdomain: notes
    target_url: http://10.0.0.6:3000
    access_policy: { access_mode: public }
    access_method: pin
`
	if result := applySetup(t, server, one, SetupOptions{}); len(result.Changes) != 0 {
		t.Fatalf("something was removed without being asked:\n%s", setupWords(result))
	}
	if words := setupWords(applySetup(t, server, one, SetupOptions{Prune: true})); words != "delete service Movies\n" {
		t.Fatalf("prune: %q", words)
	}
	users, _ := server.users.List(ctx)
	if len(users) != 3 {
		t.Fatal("prune must leave sections alone that are not in the file")
	}
	if _, err := server.ApplySetup(ctx, parseSetup(t, "users: []"), SetupOptions{Prune: true}); err == nil || !strings.Contains(err.Error(), "last active admin") {
		t.Fatalf("the last admin was removed: %v", err)
	}
}

func TestSetupFileLocksItsEntries(t *testing.T) {
	ctx := context.Background()
	server := newSetupTestServer(t)
	token := loginAsAdmin(t, server, "setup@example.com", "StrongPass123!")
	path := filepath.Join(t.TempDir(), "home.yaml")
	if err := os.WriteFile(path, []byte(wholeSetup), 0o600); err != nil {
		t.Fatal(err)
	}
	last := server.applySetupFile(ctx, path, nil)
	if last.failed {
		t.Fatal(server.setup.problem)
	}
	services, _ := server.services.List(ctx)
	anna, _ := server.users.GetByEmail(ctx, "anna@example.com")
	media, _ := server.serviceGroups.List(ctx)
	extra := applySetup(t, server, "service_groups:\n  - name: extra\n", SetupOptions{}).Changes[0].ID
	service, user := itoa(services[0].ID), itoa(anna.ID)
	for _, call := range []struct {
		method, path, body string
		status             int
	}{
		{"PATCH", "/services/" + service, `{"name":"Other"}`, 409},
		{"DELETE", "/services/" + service, "", 409},
		{"PUT", "/services", `{"name":"Films","domain_id":` + itoa(services[0].DomainID) + `,"subdomain":"films","path":"/","target_url":"http://10.0.0.1","tls_mode":"offload","access_policy":{"access_mode":"public"}}`, 409},
		{"PUT", "/domains", `{"name":"example.com","type":"root","notes":"x"}`, 409},
		{"PATCH", "/users/" + user, `{"role":"viewer"}`, 409},
		{"PATCH", "/users/" + user, `{"password":"another-password","role":"admin"}`, 200},
		{"PATCH", "/service-groups/" + itoa(media[0].ID), `{"description":"x"}`, 409},
		{"PATCH", "/service-groups/" + itoa(extra), `{"service_ids":[` + service + `]}`, 409},
		{"PATCH", "/service-groups/" + itoa(extra), `{"Service_IDs":[` + service + `]}`, 409},
		{"POST", "/service-groups/" + itoa(extra) + "/services", `{"service_id":` + service + `}`, 409},
		{"PATCH", "/service-groups/" + itoa(extra), `{"description":"x"}`, 200},
		{"PATCH", "/settings/auth", `{"auth_brand_name":"Other"}`, 409},
		{"PATCH", "/settings/auth", `{"auth_brand_name":"Home","auth_login_title":"Hello"}`, 200},
		{"PATCH", "/settings/auth", `{"Auth_Brand_Name":"Other"}`, 409},
		{"PATCH", "/settings/auth", `{"auth_brand_name":"Home","AUTH_BRAND_NAME":"Other"}`, 409},
		{"PATCH", "/settings/alerts", `{"emails":[]}`, 409},
		{"PATCH", "/settings/alerts", `{}`, 409},
		{"PATCH", "/users/" + user, `{"password":"another-password","Role":"viewer"}`, 409},
		{"PATCH", "/tunnel/settings", `{"server_endpoint":"x.example.com"}`, 409},
		{"PATCH", "/tunnel/settings", `{"devices_per_person":0}`, 409},
		{"PATCH", "/tunnel/settings", `{"dns_enabled":false}`, 409},
		{"PATCH", "/settings/request-log", `{"enabled":true}`, 409},
		{"PATCH", "/settings/request-log", `{"addresses":"full"}`, 409},
		{"PATCH", "/settings/request-log", `{"traffic_limit_gb":0}`, 409},
		{"PATCH", "/settings/request-log", `{"enabled":false,"days":30}`, 200},
		{"PATCH", "/settings/https", `{"redirect_http_to_https":false}`, 409},
		{"PATCH", "/services/" + service, `{"devices_only":false}`, 409},
		{"POST", "/blocked-addresses", `{"address":"198.51.100.7"}`, 409},
		{"POST", "/setup-file/apply", "services:\n  - {name: Films, domain: example.com, subdomain: films, target_url: 'http://10.0.0.1'}\n", 400},
	} {
		if status, body := setupCall(t, server, token, call.method, call.path, call.body); status != call.status || (status >= 400 && !strings.Contains(body, "from home.yaml")) {
			t.Errorf("%s %s: %d %s", call.method, call.path, status, body)
		}
	}
	status, body := setupCall(t, server, token, "GET", "/setup-file", "")
	if server.setup.notes = nil; strings.Contains(body, "null") {
		t.Fatalf("lists must never be null: %s", body)
	}
	if _, body := setupCall(t, server, token, "GET", "/setup-file", ""); !strings.Contains(body, `"notes":[]`) {
		t.Fatalf("no notes: %s", body)
	}
	if status != 200 || !strings.Contains(body, `"file":"home.yaml"`) || !strings.Contains(body, `"auth_brand_name"`) {
		t.Fatalf("status %d %s", status, body)
	}

	if err := os.WriteFile(path, []byte("services:\n  - name: Films\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	last = server.applySetupFile(ctx, path, last)
	if !last.failed || len(server.setupConditions()) != 1 {
		t.Fatal("a broken file must be reported")
	}
	if count, _ := server.services.Count(ctx); count != 2 {
		t.Fatal("a broken file must leave the setup alone")
	}
	if status, _ := setupCall(t, server, token, "PATCH", "/services/"+service, `{"name":"Other"}`); status != 409 {
		t.Fatal("entries stay locked while the file is broken")
	}

	if err := os.WriteFile(path, []byte("domains:\n  - name: example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if last = server.applySetupFile(ctx, path, last); last.failed || len(server.setupConditions()) != 0 {
		t.Fatalf("problem stays: %s", server.setup.problem)
	}
	if status, body := setupCall(t, server, token, "PATCH", "/services/"+service, `{"name":"Other"}`); status != 200 {
		t.Fatalf("an entry that left the file is free: %d %s", status, body)
	}
	server.FollowSetupFile(ctx, "")
	if marks, _ := server.setupMarks().List(ctx); len(marks) != 0 {
		t.Fatal("without a file nothing is locked")
	}
}

func TestApplySetupOverTheAPINeverReadsSecretsOfTheHub(t *testing.T) {
	server := newSetupTestServer(t)
	token := loginAsAdmin(t, server, "setup@example.com", "StrongPass123!")
	body := "dns_providers:\n  - name: cf\n    type: cloudflare\n    config: { api_token: { env: TEST_SETUP_TOKEN } }\n"
	status, answer := setupCall(t, server, token, "POST", "/setup-file/apply", body)
	if status != 400 || !strings.Contains(answer, "TEST_SETUP_TOKEN is not set") {
		t.Fatalf("%d %s", status, answer)
	}
	status, answer = setupCall(t, server, token, "POST", "/setup-file/apply?dry_run=true", "domains:\n  - name: example.com\n")
	if status != 200 || !strings.Contains(answer, `"applied":false`) || !strings.Contains(answer, `"action":"create"`) {
		t.Fatalf("%d %s", status, answer)
	}
	status, answer = setupCall(t, server, token, "GET", "/setup-file/export", "")
	if status != 200 || !strings.HasPrefix(answer, "# yaml-language-server: $schema="+setup.SchemaURL) || !strings.Contains(answer, "setup@example.com") {
		t.Fatalf("%d %s", status, answer)
	}
}

func onTestPostgres(t *testing.T) func(*config.Config) {
	dsn := os.Getenv("PORTLYN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set PORTLYN_TEST_POSTGRES_URL to an empty database to run this test")
	}
	return func(cfg *config.Config) { cfg.DatabaseDriver, cfg.DatabaseURL = "postgres", dsn }
}

func TestSetupWithSeveralHubsOnPostgres(t *testing.T) {
	onPostgres := onTestPostgres(t)
	hubs := []*Server{newSetupTestServer(t, onPostgres), newSetupTestServer(t, onPostgres)}
	file := filepath.Join(t.TempDir(), "home.yaml")
	if err := os.WriteFile(file, []byte(wholeSetup), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, hub := range hubs {
		wg.Go(func() { hub.applySetupFile(context.Background(), file, nil) })
	}
	wg.Wait()
	for _, hub := range hubs {
		if hub.setup.problem != "" {
			t.Error(hub.setup.problem)
		}
	}
	if count, _ := hubs[0].services.Count(context.Background()); count != 2 {
		t.Fatalf("%d services", count)
	}
	if _, err := hubs[0].ApplySetup(context.Background(), parseSetup(t, "service_groups: [{name: media}]"), SetupOptions{Prune: true}); err == nil {
		t.Fatal("locked on one hub must be locked on all")
	}
}
