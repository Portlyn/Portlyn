package setup

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func entryNamed(t *testing.T, result *Import, section, name string) Entry {
	t.Helper()
	for _, entry := range result.File.Entries[section] {
		if entry["name"] == name {
			return entry
		}
	}
	t.Fatalf("%s has no %q: %v", section, name, result.File.Entries[section])
	return nil
}

func accessMode(entry Entry) any {
	return entry["access_policy"].(map[string]any)["access_mode"]
}

func TestImportFromPangolin(t *testing.T) {
	result, err := FromPangolin([]byte(`
sites:
  home: { name: Home }
proxy-resources:
  open:
    name: Open
    protocol: http
    full-domain: www.example.co.uk
    host-header: intern.lan
    headers: [{ name: X-From, value: outside }, { name: X-Api-Key, value: hunter3 }]
    response-headers: [{ name: X-Robots-Tag, value: noindex }]
    maintenance: { enabled: true, type: forced, title: Closed, message: Back on Monday }
    targets:
      - { site: home, hostname: localhost, method: http, port: 8080, healthcheck: { hostname: localhost, port: 8080, path: /up, status: 204, interval: 5 } }
      - { site: home, hostname: other, method: http, port: 8080 }
      - { site: home, hostname: api, method: https, port: 8443, path: /api, path-match: prefix }
      - { site: home, hostname: grpc, method: h2c, port: 9000, path: /grpc, rewrite-match: stripPrefix }
      - { site: home, hostname: other, method: http, port: 8081, path: /grpc }
  team:
    name: Team
    full-domain: team.example.co.uk
    auth: { sso-enabled: true, sso-roles: [Member] }
    targets: [{ hostname: 10.0.0.2, method: http, port: 80 }]
  few:
    name: Few
    full-domain: few.example.co.uk
    auth: { sso-enabled: true, sso-users: [ben@example.com] }
    targets: [{ hostname: 10.0.0.2, method: http, port: 80 }]
  locked:
    name: Locked
    full-domain: locked.example.co.uk
    auth: { password: hunter2 }
    targets: [{ hostname: 10.0.0.3, method: http, port: 80 }]
  strict:
    name: Strict
    full-domain: strict.example.co.uk
    rules:
      - { action: deny, match: country, value: XX }
      - { action: allow, match: path, value: /health }
      - { action: deny, match: method, value: "post, PUT" }
    targets: [{ hostname: 10.0.0.4, method: http, port: 80 }]
  game:
    name: Game
    protocol: udp
    proxy-port: 25565
    targets: [{ site: home, hostname: 10.0.0.5, port: 19132 }]
client-resources:
  lan: { name: LAN }
`))
	if err != nil {
		t.Fatal(err)
	}
	open := entryNamed(t, result, Services, "Open")
	if open["domain"] != "example.co.uk" || open["subdomain"] != "www" || open["target_url"] != nil || accessMode(open) != "public" {
		t.Errorf("open: %v", open)
	}
	if targets := fmt.Sprint(open["targets"], open["spread_targets"]); targets != "[map[node:Home url:http://localhost:8080] map[node:Home url:http://other:8080]] true" {
		t.Errorf("targets: %s", targets)
	}
	if open["health_path"] != "/up" || open["health_status"] != 204 || open["health_interval"] != 30 {
		t.Errorf("health check: %v", open)
	}
	if delivery := fmt.Sprint(open["delivery"]); delivery != "map[maintenance:map[on:true text:Closed\nBack on Monday] "+
		"request_headers:[map[name:X-From value:outside] map[name:X-Api-Key value:map[env:OPEN_X_API_KEY]] map[name:Host value:intern.lan]] "+
		"response_headers:[map[name:X-Robots-Tag value:noindex]]]" {
		t.Errorf("delivery: %s", delivery)
	}
	if grpc := entryNamed(t, result, Services, "Open /grpc"); grpc["target_url"] != "http://grpc:9000" || grpc["node"] != "Home" || grpc["delivery"].(map[string]any)["http2"] != true || grpc["delivery"].(map[string]any)["keep_path"] != nil {
		t.Errorf("grpc: %v", grpc)
	}
	if rules := fmt.Sprint(entryNamed(t, result, Services, "Strict")["access_rules"]); !strings.Contains(rules, "map[action:deny methods:[POST PUT]]") {
		t.Errorf("rules: %s", rules)
	}
	if api := entryNamed(t, result, Services, "Open /api"); api["path"] != "/api" || api["target_url"] != "https://api:8443" || api["delivery"].(map[string]any)["keep_path"] != true {
		t.Errorf("api: %v", api)
	}
	if few := entryNamed(t, result, Services, "Few"); accessMode(few) != "restricted" || few["access_policy"].(map[string]any)["allowed_groups"] != nil || fmt.Sprint(few["access_policy"].(map[string]any)["allowed_users"]) != "[ben@example.com]" {
		t.Errorf("only some people could use it before: %v", few)
	}
	if mode := accessMode(entryNamed(t, result, Services, "Team")); mode != "restricted" {
		t.Errorf("team: %v", mode)
	}
	entryNamed(t, result, Groups, "Member")
	for _, name := range []string{"Locked", "Strict"} {
		if mode := accessMode(entryNamed(t, result, Services, name)); mode != "authenticated" {
			t.Errorf("%s became %v although something is missing", name, mode)
		}
	}
	if game := entryNamed(t, result, Ports, "Game"); game["listen_port"] != 25565 || game["target_port"] != 19132 {
		t.Errorf("game: %v", game)
	}
	left := strings.Join(result.LeftOut, "\n")
	for _, want := range []string{"Open: target other, it does not fit", "put it in the variable OPEN_X_API_KEY", "Locked: password", "Strict: rule to deny country XX", "lan: private resource"} {
		if !strings.Contains(left, want) {
			t.Errorf("missing %q in:\n%s", want, left)
		}
	}
	if strings.Contains(left, "hunter") {
		t.Error("a secret is in the list")
	}
}

func TestImportFromNginxProxyManager(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE proxy_host (id INTEGER, is_deleted INTEGER, domain_names TEXT, forward_scheme TEXT, forward_host TEXT, forward_port INTEGER, access_list_id INTEGER, advanced_config TEXT, locations TEXT, enabled INTEGER)`,
		`CREATE TABLE access_list (id INTEGER, name TEXT, satisfy_any INTEGER)`,
		`CREATE TABLE access_list_client (id INTEGER, access_list_id INTEGER, address TEXT, directive TEXT)`,
		`CREATE TABLE access_list_auth (id INTEGER, access_list_id INTEGER, username TEXT, password TEXT)`,
		`CREATE TABLE stream (is_deleted INTEGER, incoming_port INTEGER, forwarding_host TEXT, forwarding_port INTEGER, tcp_forwarding INTEGER, udp_forwarding INTEGER, enabled INTEGER)`,
		`CREATE TABLE redirection_host (id INTEGER, is_deleted INTEGER, domain_names TEXT, forward_scheme TEXT, forward_domain_name TEXT, forward_http_code INTEGER, preserve_path INTEGER, advanced_config TEXT, enabled INTEGER)`,
		`CREATE TABLE dead_host (id INTEGER, is_deleted INTEGER, domain_names TEXT)`,
		`INSERT INTO proxy_host VALUES (1, 0, '["films.example.com","example.com"]', 'https', '10.0.0.5', 8920, 0, 'gzip on;', '[{"path":"/api","forward_scheme":"http","forward_host":"10.0.0.6","forward_port":80}]', 1)`,
		`INSERT INTO proxy_host VALUES (2, 1, '["gone.example.com"]', 'http', '10.0.0.5', 80, 0, '', '[]', 1)`,
		`INSERT INTO proxy_host VALUES (3, 0, '["lan.example.com"]', 'http', '10.0.0.7', 80, 1, '', '[]', 0)`,
		`INSERT INTO proxy_host VALUES (5, 0, '["nas.example.com"]', 'http', '10.0.0.7', 80, 1, '', '[]', 1)`,
		`INSERT INTO proxy_host VALUES (4, 0, '["login.example.com"]', 'http', '10.0.0.8', 80, 2, '', '[]', 1)`,
		`INSERT INTO access_list VALUES (1, 'lan', 0), (2, 'people', 0)`,
		`INSERT INTO access_list_client VALUES (1, 1, '192.168.0.0/16', 'allow')`,
		`INSERT INTO access_list_auth VALUES (1, 2, 'anna', 'hunter2')`,
		`INSERT INTO stream VALUES (0, 2222, '10.0.0.9', 22, 1, 0, 1)`,
		`INSERT INTO redirection_host VALUES (1, 0, '["old.example.com"]', 'auto', 'new.example.org', 301, 1, '', 1)`,
		`INSERT INTO dead_host VALUES (1, 0, '["gone.example.com"]')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	_ = db.Close()

	result, err := FromNginxProxyManager(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if count := len(result.File.Entries[Services]); count != 8 {
		t.Fatalf("%d services: %v", count, result.File.Entries[Services])
	}
	films := entryNamed(t, result, Services, "films.example.com")
	if films["target_url"] != "https://10.0.0.5:8920" || films["upstream_skip_verify"] != true || accessMode(films) != "public" {
		t.Errorf("films: %v", films)
	}
	if lan := entryNamed(t, result, Services, "lan.example.com"); lan["enabled"] != false || lan["ip_allowlist"].([]any)[0] != "network:lan" {
		t.Errorf("lan: %v", lan)
	}
	if networks := fmt.Sprint(result.File.Entries[Networks]); networks != "[map[addresses:[192.168.0.0/16] name:lan]]" {
		t.Errorf("networks: %s", networks)
	}
	if old := entryNamed(t, result, Services, "old.example.com"); old["target_url"] != "https://new.example.org" || fmt.Sprint(old["delivery"]) != "map[redirect:map[keep_path:true on:true permanent:true]]" {
		t.Errorf("redirect: %v", old)
	}
	if api := entryNamed(t, result, Services, "films.example.com /api"); api["delivery"].(map[string]any)["keep_path"] != true {
		t.Errorf("location: %v", api)
	}
	if mode := accessMode(entryNamed(t, result, Services, "login.example.com")); mode != "authenticated" {
		t.Errorf("a host with logins became %v", mode)
	}
	if port := entryNamed(t, result, Ports, "Port 2222"); port["target_port"] != 22 || port["protocol"] != "tcp" {
		t.Errorf("port: %v", port)
	}
	left := strings.Join(result.LeftOut, "\n")
	for _, want := range []string{"own Nginx settings", "the logins of access list people", "gone.example.com: 404 host"} {
		if !strings.Contains(left, want) {
			t.Errorf("missing %q in:\n%s", want, left)
		}
	}
}
