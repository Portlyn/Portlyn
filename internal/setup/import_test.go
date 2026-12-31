package setup

import (
	"context"
	"database/sql"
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
    targets:
      - { site: home, hostname: localhost, method: http, port: 8080 }
      - { site: home, hostname: other, method: http, port: 8080 }
      - { site: home, hostname: api, method: https, port: 8443, path: /api, path-match: prefix }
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
	if open["domain"] != "example.co.uk" || open["subdomain"] != "www" || open["node"] != "Home" || accessMode(open) != "public" {
		t.Errorf("open: %v", open)
	}
	if api := entryNamed(t, result, Services, "Open /api"); api["path"] != "/api" || api["target_url"] != "https://api:8443" {
		t.Errorf("api: %v", api)
	}
	if few := entryNamed(t, result, Services, "Few"); accessMode(few) != "restricted" || few["access_policy"].(map[string]any)["allowed_groups"] != nil {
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
	for _, want := range []string{"Open: target other", "Locked: password", "Strict: rule to deny country XX", "lan: private resource"} {
		if !strings.Contains(left, want) {
			t.Errorf("missing %q in:\n%s", want, left)
		}
	}
	if strings.Contains(left, "hunter2") {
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
		`CREATE TABLE redirection_host (id INTEGER, is_deleted INTEGER, domain_names TEXT)`,
		`CREATE TABLE dead_host (id INTEGER, is_deleted INTEGER, domain_names TEXT)`,
		`INSERT INTO proxy_host VALUES (1, 0, '["films.example.com","example.com"]', 'https', '10.0.0.5', 8920, 0, 'gzip on;', '[{"path":"/api","forward_scheme":"http","forward_host":"10.0.0.6","forward_port":80}]', 1)`,
		`INSERT INTO proxy_host VALUES (2, 1, '["gone.example.com"]', 'http', '10.0.0.5', 80, 0, '', '[]', 1)`,
		`INSERT INTO proxy_host VALUES (3, 0, '["lan.example.com"]', 'http', '10.0.0.7', 80, 1, '', '[]', 0)`,
		`INSERT INTO proxy_host VALUES (4, 0, '["login.example.com"]', 'http', '10.0.0.8', 80, 2, '', '[]', 1)`,
		`INSERT INTO access_list VALUES (1, 'lan', 0), (2, 'people', 0)`,
		`INSERT INTO access_list_client VALUES (1, 1, '192.168.0.0/16', 'allow')`,
		`INSERT INTO access_list_auth VALUES (1, 2, 'anna', 'hunter2')`,
		`INSERT INTO stream VALUES (0, 2222, '10.0.0.9', 22, 1, 0, 1)`,
		`INSERT INTO redirection_host VALUES (1, 0, '["old.example.com"]')`,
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
	if count := len(result.File.Entries[Services]); count != 6 {
		t.Fatalf("%d services: %v", count, result.File.Entries[Services])
	}
	films := entryNamed(t, result, Services, "films.example.com")
	if films["target_url"] != "https://10.0.0.5:8920" || films["upstream_skip_verify"] != true || accessMode(films) != "public" {
		t.Errorf("films: %v", films)
	}
	if lan := entryNamed(t, result, Services, "lan.example.com"); lan["enabled"] != false || lan["ip_allowlist"].([]any)[0] != "192.168.0.0/16" {
		t.Errorf("lan: %v", lan)
	}
	if mode := accessMode(entryNamed(t, result, Services, "login.example.com")); mode != "authenticated" {
		t.Errorf("a host with logins became %v", mode)
	}
	if port := entryNamed(t, result, Ports, "Port 2222"); port["target_port"] != 22 || port["protocol"] != "tcp" {
		t.Errorf("port: %v", port)
	}
	left := strings.Join(result.LeftOut, "\n")
	for _, want := range []string{"own Nginx settings", "the logins of access list people", "old.example.com: redirection"} {
		if !strings.Contains(left, want) {
			t.Errorf("missing %q in:\n%s", want, left)
		}
	}
}
