package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/geoip/geoiptest"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

type geoServer struct {
	*Server
	t     *testing.T
	token string
	dir   string
}

// newGeoServer is a hub that reaches none of the download servers.
func newGeoServer(t *testing.T) *geoServer {
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) { cfg.TrustedProxyCIDRs = []string{"192.0.2.1/32"} })
	t.Cleanup(cleanup)
	server.proxy = proxy.NewManager(store.NewRoutingStore(server.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(), nil, nil, nil, nil, proxy.ManagerOptions{ServiceDeploymentStore: server.services})
	dir := t.TempDir()
	server.SetCountryDatabase(server.geoip, geoip.NewUpdater(server.geoip, geoip.Options{
		Dir: filepath.Join(dir, "geo"),
		Config: func(ctx context.Context) (geoip.Config, error) {
			settings, err := server.appSettings.Get(ctx)
			if err != nil || !settings.CountryDatabaseEnabled {
				return geoip.Config{}, err
			}
			hashes, err := server.countryUploads.Hashes(ctx)
			out := geoip.Config{Enabled: true, Path: settings.GeoIPDBPath, Uploads: map[geoip.Kind]string{}}
			for kind, sum := range hashes {
				out.Uploads[geoip.Kind(kind)] = sum
			}
			return out, err
		},
		Upload: func(ctx context.Context, kind geoip.Kind) ([]byte, error) {
			return server.countryUploads.Load(ctx, string(kind))
		},
	}))
	server.auth.SetAPITokenStore(server.apiTokens)
	g := &geoServer{Server: server, t: t, dir: dir}
	g.signIn(domain.RoleAdmin)
	return g
}

func (g *geoServer) signIn(role string) {
	g.t.Helper()
	prefix, token, hash, err := auth.GenerateAPIToken()
	if err != nil {
		g.t.Fatal(err)
	}
	if err := g.apiTokens.Create(context.Background(), &domain.APIToken{Name: role, Prefix: prefix, TokenHash: hash, Role: role}); err != nil {
		g.t.Fatal(err)
	}
	g.token = token
}

// call sends a request from the given address, through a trusted proxy.
func (g *geoServer) call(from, method, path string, body io.Reader, out any) int {
	g.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, body)
	req.RemoteAddr = "192.0.2.1:4711"
	req.Header.Set("X-Forwarded-For", from)
	req.Header.Set("Authorization", "Bearer "+g.token)
	rec := httptest.NewRecorder()
	g.Router().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			g.t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
		}
	}
	return rec.Code
}

func (g *geoServer) send(method, path, body string, out any) int {
	g.t.Helper()
	return g.call("203.0.113.7", method, path, strings.NewReader(body), out)
}

// useOwnFile loads a small file, uploads have to be complete ones.
func (g *geoServer) useOwnFile(built time.Time) {
	g.t.Helper()
	path := filepath.Join(g.dir, "own.mmdb")
	content := geoiptest.Build(g.t, "GeoLite2-Country", built, geoiptest.Countries(geoiptest.Table{
		"203.0.113.0/24":  geoiptest.Country("FR"),
		"198.51.100.0/24": geoiptest.Country("DE"),
	}))
	if err := os.WriteFile(path, content, 0o600); err != nil {
		g.t.Fatal(err)
	}
	if status := g.send("PATCH", "/settings/network", fmt.Sprintf(`{"geoip_db_path":%q}`, path), nil); status != http.StatusOK {
		g.t.Fatalf("settings: %d", status)
	}
}

type apiProblem struct {
	Error struct{ Code, Message string } `json:"error"`
}

func (g *geoServer) refuses(method, path, body string, status int, code string) {
	g.t.Helper()
	var problem apiProblem
	if got := g.send(method, path, body, &problem); got != status || problem.Error.Code != code {
		g.t.Fatalf("%s %s %s: got %d %+v, want %d %s", method, path, body, got, problem, status, code)
	}
}

const gamePort = `"name":"game","protocol":"tcp","listen_port":25565,"target_host":"192.168.1.5"`

func TestCountryRulesNeedALoadedDatabase(t *testing.T) {
	g := newGeoServer(t)
	g.refuses("POST", "/port-forwards", `{`+gamePort+`,"allowed_countries":["DE"]}`, 409, "country_database_off")
	g.refuses("POST", "/port-forwards", `{`+gamePort+`,"blocked_asns":[3320]}`, 409, "country_database_off")
	g.refuses("POST", "/port-forwards", `{`+gamePort+`,"allowed_countries":["UK"]}`, 400, "validation_error")
	g.refuses("POST", "/port-forwards", `{`+gamePort+`,"blocked_asns":[0]}`, 400, "validation_error")
	if status := g.send("PATCH", "/settings/network", `{"country_database_enabled":true}`, nil); status != http.StatusOK {
		t.Fatalf("got %d", status)
	}
	g.refuses("POST", "/port-forwards", `{`+gamePort+`,"allowed_countries":["DE"]}`, 409, "country_database_loading")

	g.useOwnFile(time.Now())
	g.refuses("POST", "/port-forwards", `{`+gamePort+`,"blocked_asns":[3320]}`, 409, "network_operators_missing")
	var port struct {
		ID               uint     `json:"id"`
		AllowedCountries []string `json:"allowed_countries"`
		BlockedASNs      []uint   `json:"blocked_asns"`
	}
	if status := g.send("POST", "/port-forwards", `{`+gamePort+`,"allowed_countries":["de","XK"]}`, &port); status != http.StatusCreated || strings.Join(port.AllowedCountries, " ") != "DE XK" || port.BlockedASNs == nil {
		t.Fatalf("got %d %+v", status, port)
	}

	if status := g.send("PATCH", "/settings/network", `{"country_database_enabled":false}`, nil); status != http.StatusOK {
		t.Fatalf("got %d", status)
	}
	path := fmt.Sprintf("/port-forwards/%d", port.ID)
	for body, want := range map[string]int{
		`{"name":"renamed","allowed_countries":["DE","XK"]}`: 200,
		`{"allowed_countries":["DE","XK","FR"]}`:             409,
		`{"blocked_countries":["FR"]}`:                       409,
	} {
		if got := g.send("PATCH", path, body, nil); got != want {
			t.Errorf("%s: got %d, want %d", body, got, want)
		}
	}
	if got := g.send("PATCH", path, `{"allowed_countries":[]}`, nil); got != 200 {
		t.Errorf("removing the rules has to work without a database, got %d", got)
	}
}

func TestServicesTakeCountryAndOperatorRules(t *testing.T) {
	g := newGeoServer(t)
	dom := &domain.Domain{Name: "example.com", Type: "root"}
	if err := g.domains.Create(context.Background(), dom); err != nil {
		t.Fatal(err)
	}
	service := func(rules string) string {
		return fmt.Sprintf(`{"name":"photos","domain_id":%d,"path":"/","target_url":"http://10.0.0.5","tls_mode":"offload","access_policy":{"access_mode":"public"}%s}`, dom.ID, rules)
	}
	g.refuses("POST", "/services", service(`,"allowed_countries":["DE"]`), 409, "country_database_off")
	g.refuses("PUT", "/services", service(`,"allowed_countries":["DE"]`), 409, "country_database_off")
	g.useOwnFile(time.Now())
	var created struct {
		ID               uint     `json:"id"`
		AllowedCountries []string `json:"allowed_countries"`
		BlockedASNs      []uint   `json:"blocked_asns"`
	}
	if status := g.send("POST", "/services", service(`,"allowed_countries":["DE"]`), &created); status != http.StatusCreated || created.BlockedASNs == nil {
		t.Fatalf("got %d %+v", status, created)
	}
	g.refuses("PATCH", fmt.Sprintf("/services/%d", created.ID), `{"blocked_countries":["ZZ"]}`, 400, "validation_error")

	explain := func(ip string) (string, string) {
		t.Helper()
		var out explainResponse
		if status := g.send("POST", fmt.Sprintf("/services/%d/explain", created.ID), fmt.Sprintf(`{"client_ip":%q}`, ip), &out); status != http.StatusOK {
			t.Fatalf("got %d", status)
		}
		for _, step := range out.Steps {
			if step.Name == "country" {
				return out.Decision, step.Message
			}
		}
		return out.Decision, ""
	}
	for ip, want := range map[string]string{"198.51.100.4": "allowed", "203.0.113.7": "deny_country", "9.9.9.9": "deny_country", "192.168.1.9": "allowed"} {
		if decision, message := explain(ip); decision != want || message == "" {
			t.Errorf("%s: got %s, %q, want %s", ip, decision, message, want)
		}
	}
	g.geoip = geoip.NewLookup()
	if status := g.send("PUT", "/services", service(`,"allowed_countries":["DE"]`), nil); status != http.StatusOK {
		t.Fatalf("saving the same rules again failed: %d", status)
	}
}

func TestPlaceOfTheCaller(t *testing.T) {
	g := newGeoServer(t)
	g.useOwnFile(time.Now())
	type place struct {
		IP, Network, Country, Refused string
		Local                         bool
	}
	for from, want := range map[string]place{
		"203.0.113.7":            {IP: "203.0.113.7", Network: "203.0.113.7", Country: "FR"},
		"2001:67c:2e8:22::c1":    {IP: "2001:67c:2e8:22::c1", Network: "2001:67c:2e8:22::/64", Country: "NL"},
		"192.168.7.20":           {IP: "192.168.7.20", Network: "192.168.7.0/24", Local: true},
		"::ffff:198.51.100.1":    {IP: "198.51.100.1", Network: "198.51.100.1", Country: "DE"},
		"127.0.0.1, 192.168.7.2": {IP: "192.168.7.2", Network: "192.168.7.0/24", Local: true},
	} {
		var got place
		if status := g.call(from, "GET", "/geo/lookup", nil, &got); status != http.StatusOK || got != want {
			t.Errorf("%s: got %d %+v, want %+v", from, status, got, want)
		}
	}
	g.refuses("GET", "/geo/lookup?ip=home", "", 400, "validation_error")

	for body, want := range map[string]string{
		`{}`:                                  "",
		`{"allowed_countries":["DE"]}`:        "country_not_allowed",
		`{"allowed_countries":["fr"]}`:        "",
		`{"ip_allowlist":["192.168.0.0/16"]}`: "network_not_allowed",
		`{"ip_allowlist":["192.168.0.0/16","203.0.113.7"]}`:              "",
		`{"blocked_asns":[3320]}`:                                        "no_country_database",
		`{"ip_blocklist":["203.0.113.0/24"],"blocked_countries":["US"]}`: "blocked_network",
	} {
		var got place
		if status := g.send("POST", "/geo/check", body, &got); status != http.StatusOK || got.Refused != want {
			t.Errorf("%s: got %d %q, want %q", body, status, got.Refused, want)
		}
	}
	var got place
	if g.call("127.0.0.1", "POST", "/geo/check", strings.NewReader(`{"ip_allowlist":["203.0.113.7"]}`), &got); got.Refused != "" || got.Network != "" {
		t.Errorf("an SSH tunnel says nothing about the person: %+v", got)
	}
}

func TestCountryDatabaseSettings(t *testing.T) {
	g := newGeoServer(t)
	type settings struct {
		Path     string `json:"geoip_db_path"`
		Loaded   bool   `json:"geoip_available"`
		Database struct {
			State, Source string
			UsedBy        int `json:"used_by"`
		} `json:"country_database"`
	}
	read := func(method, body string) settings {
		t.Helper()
		var out settings
		if status := g.send(method, "/settings/network", body, &out); status != http.StatusOK {
			t.Fatalf("got %d", status)
		}
		return out
	}
	if got := read("GET", ""); got.Database.State != "off" || got.Loaded {
		t.Fatalf("got %+v", got)
	}
	g.refuses("POST", "/settings/network/country-database/update", "", 409, "country_database_not_automatic")
	g.useOwnFile(time.Now())
	if got := read("GET", ""); got.Database.State != "ready" || got.Database.Source != "file" || !got.Loaded {
		t.Fatalf("got %+v", got)
	}
	// What scripts for 1.7 send.
	if got := read("PATCH", `{"geoip_db_path":""}`); got.Database.State != "off" || got.Loaded {
		t.Fatalf("clearing the path has to turn it off, got %+v", got)
	}
	if got := read("PATCH", `{"country_database_enabled":true}`); got.Database.State != "loading" {
		t.Fatalf("got %+v", got)
	}
	if status := g.send("POST", "/settings/network/country-database/update", "", nil); status != http.StatusAccepted {
		t.Fatalf("got %d", status)
	}
	if got := read("PATCH", `{"geoip_db_path":"","crowdsec_poll_interval_secs":30}`); got.Database.State != "loading" {
		t.Fatalf("an unchanged path must not turn it off, got %+v", got)
	}
}

func TestUploadRefusesWhatIsNotADatabase(t *testing.T) {
	g := newGeoServer(t)
	const path = "/settings/network/country-database/upload"
	g.refuses("POST", path, "hello", 400, "invalid_country_database")
	big := bytes.Repeat([]byte("a"), 3<<20)
	var problem apiProblem
	if status := g.call("203.0.113.7", "POST", path, bytes.NewReader(big), &problem); status != 400 || !strings.Contains(problem.Error.Message, ".mmdb") {
		t.Fatalf("the usual limit of 1 MB applied: %d %+v", status, problem)
	}
	if status := g.send("DELETE", path, "", nil); status != http.StatusOK {
		t.Fatalf("got %d", status)
	}
	g.signIn(domain.RoleViewer)
	for _, method := range []string{"POST", "DELETE"} {
		if status := g.send(method, path, "", nil); status != http.StatusForbidden {
			t.Fatalf("a viewer got %d", status)
		}
	}
}

func TestOverviewWarnsAboutCountryRules(t *testing.T) {
	g := newGeoServer(t)
	g.useOwnFile(time.Now())
	if status := g.send("POST", "/port-forwards", `{`+gamePort+`,"allowed_countries":["DE"]}`, nil); status != http.StatusCreated {
		t.Fatalf("got %d", status)
	}
	codes := func() string {
		t.Helper()
		items, err := g.countryDatabaseWarnings(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, item := range items {
			out = append(out, fmt.Sprint(item["code"], item["names"]))
		}
		return strings.Join(out, ", ")
	}
	if got := codes(); got != "" {
		t.Fatalf("got %s", got)
	}
	g.useOwnFile(time.Now().Add(-50 * 24 * time.Hour))
	if got := codes(); got != "country_database_outdated<nil>" {
		t.Fatalf("got %s", got)
	}
	g.send("PATCH", "/settings/network", `{"country_database_enabled":false}`, nil)
	if got := codes(); got != "country_database_missing[game]" {
		t.Fatalf("got %s", got)
	}
}

func TestAccessLogFiltersByCountryAndOperator(t *testing.T) {
	g := newGeoServer(t)
	recorder, err := accesslog.New(accesslog.Options{Capacity: 10})
	if err != nil {
		t.Fatal(err)
	}
	g.SetAccessLog(recorder)
	for _, entry := range []accesslog.Entry{{Path: "/a", Country: "FR", ASN: 64500}, {Path: "/b", Country: "DE", ASN: 3320}, {Path: "/c"}} {
		entry.Time = time.Now()
		recorder.Record(entry)
	}
	for query, want := range map[string]string{"": "/c/b/a", "?country=fr": "/a", "?country=FR,DE": "/b/a", "?asn=AS3320": "/b", "?asn=3320&country=FR": ""} {
		var out struct{ Items []accesslog.Entry }
		g.send("GET", "/access-logs"+query, "", &out)
		got := ""
		for _, item := range out.Items {
			got += item.Path
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", query, got, want)
		}
	}
}
