package http

import (
	"context"
	"strings"
	"testing"
	"time"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
)

const setupWithEverything = `
settings:
  docker_labels: true
  auth_texts:
    de: { login_title: Hallo }
nodes:
  - name: nas
    docker_labels: true
  - name: attic
networks:
  - name: Home
    addresses: [203.0.113.0/24]
  - name: Attic
    kind: node
    node: attic
  - name: Phones
    kind: devices
users:
  - email: anna@example.com
    password: a-first-password
groups:
  - name: Kids
sign_in_providers:
  - name: House
    kind: other
    issuer_url: https://id.example.com
    client_id: portlyn
    client_secret: first-client-secret
    newcomers: domains
    email_domains: [example.com]
    approve_newcomers: true
client_authorities:
  - certificate_pem: |
AUTHORITY
domains:
  - name: example.com
    type: root
    www_redirect: to_bare
    ip_blocklist: ["network:Attic"]
service_groups:
  - name: Family
    default_access_policy:
      access_mode: restricted
      allowed_users: [anna@example.com]
    access_method_config:
      client_cert: accepted
    access_rules:
      - { action: allow, sources: ["network:Home"] }
services:
  - name: Photos
    domain: example.com
    subdomain: photos
    targets:
      - { url: "http://10.0.0.5:2342", node: nas, mac: "00:11:22:33:44:55" }
      - { url: "http://10.0.0.6:2342", node: attic }
    spread_targets: true
    health_path: /health
    health_status: 204
    health_interval: 60
    delivery:
      maintenance: { when_down: true, text: Back soon, until: 2031-01-02T03:04:05Z, networks: ["network:Home"] }
      request_headers:
        - { name: X-Api-Key, value: { env: TEST_SETUP_TOKEN } }
        - { name: X-Seen, value: "{client_ip}" }
        - { name: Referer, remove: true }
      response_headers: [{ name: X-Robots-Tag, value: noindex }]
      security_headers: true
      keep_path: true
      answer_seconds: 90
      upload_mb: 500
      compress: true
      http2: true
    stays_open: true
    access_method_config:
      client_cert: required
    ip_allowlist: ["network:Home"]
    access_rules:
      - { action: deny, sources: ["!network:Phones"], methods: [POST] }
  - name: Old
    domain: example.com
    subdomain: old
    target_url: https://new.example.org
    delivery:
      redirect: {}
  - name: Music
    domain: example.com
    subdomain: music
    target_url: http://10.0.0.8:4040
    node: nas
    container: { name: navidrome, port: 4533 }
  - name: Family only
    domain: example.com
    subdomain: family
    target_url: http://10.0.0.9
    service_groups: [Family]
    use_group_policy: true
ports:
  - name: Survival
    protocol: tcp
    listen_port: 25565
    target_host: 10.0.0.7
    game: minecraft-java
    hostname: survival.example.com
    join_required: true
    start_page: some
    start_page_groups: [Kids]
    start_page_users: [anna@example.com]
    proxy_protocol: true
    proxy_protocol_version: 1
    stays_open: true
    ip_allowlist: ["network:Home"]
  - name: Creative
    protocol: tcp
    listen_port: 25565
    target_host: 10.0.0.8
    game: minecraft-java
    hostname: creative.example.com
webhooks:
  - name: Chat
    url: https://8.8.4.4/first-hook-token
    format: discord
    event_types: [login_failed]
  - name: Own
    url: https://8.8.8.8/in
    secret: a-secret-of-at-least-16
    active: false
`

func everything(t *testing.T) string {
	t.Helper()
	authority, _, err := clientcert.NewAuthority("Company", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	pem := "      " + strings.ReplaceAll(strings.TrimSpace(authority.CertificatePEM), "\n", "\n      ")
	return strings.Replace(setupWithEverything, "AUTHORITY", pem, 1)
}

func exportSetup(t *testing.T, server *Server) string {
	t.Helper()
	data, err := server.ExportSetup(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestSetupHoldsEverything(t *testing.T) {
	text := everything(t)
	server := newSetupTestServer(t)
	if words := setupWords(applySetup(t, server, text, SetupOptions{})); !strings.Contains(words, "certificate_pem: a certificate\n") {
		t.Errorf("a certificate is not for reading:\n%s", words)
	}
	if again := applySetup(t, server, text, SetupOptions{}); len(again.Changes) != 0 {
		t.Fatalf("the same file changed something:\n%s", setupWords(again))
	}
	exported := exportSetup(t, server)
	for _, secret := range []string{"dns-secret", "first-client-secret", "first-hook-token", "a-secret-of-at-least-16"} {
		if strings.Contains(exported, secret) {
			t.Errorf("the export has the secret %q", secret)
		}
	}
	for _, want := range []string{"docker_labels: true", "network:Home", "'!network:Phones'", "X_API_KEY", "client_cert: required", "navidrome", "www_redirect: to_bare",
		"hostname: survival.example.com", "join_required: true", "start_page: some", "start_page_groups:\n      - Kids", "proxy_protocol_version: 1", "spread_targets: true", "name: Company", "BEGIN CERTIFICATE",
		"00:11:22:33:44:55", "node: attic", "until: \"2031-01-02T03:04:05Z\"", "newcomers: domains", "login_title: Hallo", "{env: CHAT_URL}", "{env: OWN_SECRET}"} {
		if !strings.Contains(exported, want) {
			t.Errorf("the export misses %q", want)
		}
	}
	if strings.Contains(exported, "network:1") || strings.Contains(exported, "node_id") || strings.Contains(exported, "CHAT_SECRET") {
		t.Error("the export has a number or a secret that means nothing elsewhere")
	}
	if t.Failed() {
		t.Fatal(exported)
	}
	if same := applySetup(t, server, exported, SetupOptions{}); len(same.Changes) != 0 {
		t.Fatalf("the export changes the hub it is from:\n%s", setupWords(same))
	}

	for name, value := range map[string]string{
		"PHOTOS_X_API_KEY": "dns-secret", "HOUSE_CLIENT_SECRET": "first-client-secret", "ANNA_EXAMPLE_COM_PASSWORD": "a-first-password",
		"CHAT_URL": "https://8.8.4.4/first-hook-token", "OWN_URL": "https://8.8.8.8/in", "OWN_SECRET": "a-secret-of-at-least-16",
	} {
		t.Setenv(name, value)
	}
	other := newSetupTestServer(t)
	// Numbers must not matter.
	if err := other.namedNetworks.Create(context.Background(), &domain.NamedNetwork{Name: "Zoo", Kind: domain.NetworkKindDevices}); err != nil {
		t.Fatal(err)
	}
	applySetup(t, other, exported, SetupOptions{Prune: true})
	if copied := exportSetup(t, other); copied != exported {
		t.Fatalf("the copy differs:\n%s\n%s", exported, copied)
	}
	services, err := other.services.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, service := range services {
		if service.Name == "Photos" && service.Delivery.RequestHeaders[0].Value != "dns-secret" {
			t.Errorf("header: %+v", service.Delivery.RequestHeaders)
		}
	}
}
