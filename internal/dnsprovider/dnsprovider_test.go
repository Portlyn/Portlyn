package dnsprovider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/libdns/libdns"

	"portlyn/internal/domain"
)

type fakeZone struct {
	records   []libdns.Record
	writeErr  error
	deleteAll bool
	hang      bool
}

func (f *fakeZone) GetRecords(context.Context, string) ([]libdns.Record, error) {
	return slices.Clone(f.records), nil
}

func (f *fakeZone) AppendRecords(_ context.Context, _ string, items []libdns.Record) ([]libdns.Record, error) {
	if f.hang {
		select {}
	}
	if f.writeErr != nil {
		return nil, f.writeErr
	}
	f.records = append(f.records, items...)
	return items, nil
}

func (f *fakeZone) DeleteRecords(_ context.Context, _ string, items []libdns.Record) ([]libdns.Record, error) {
	for _, item := range items {
		before := len(f.records)
		f.records = slices.DeleteFunc(f.records, func(have libdns.Record) bool {
			a, b := have.RR(), item.RR()
			return a.Name == b.Name && a.Type == b.Type && (f.deleteAll || a.Data == b.Data)
		})
		if len(f.records) == before {
			return nil, errors.New("record not found")
		}
	}
	return items, nil
}

func (f *fakeZone) lines() []string {
	var out []string
	for _, record := range f.records {
		entry := record.RR()
		out = append(out, entry.Name+" "+entry.Type+" "+entry.Data)
	}
	slices.Sort(out)
	return out
}

func fakeClient(name string, zone *fakeZone, zones []string, listErr error) *Client {
	kind, _ := TypeOf(name)
	return &Client{Type: kind, records: zone, secrets: []string{"s3cret-token"}, zones: func(context.Context) ([]string, error) {
		return zones, listErr
	}}
}

func TestEveryProviderOpensWithItsFields(t *testing.T) {
	for _, kind := range Types() {
		config := map[string]string{"unknown": "x"}
		for _, field := range kind.Fields {
			if field.Required {
				config[field.Key] = "value"
				if len(field.Options) > 0 {
					config[field.Key] = field.Options[0].Value
				}
			}
		}
		client, err := Open(kind.Type, config)
		if err != nil || client.records == nil {
			t.Errorf("%s: %v", kind.Type, err)
		}
		for _, field := range kind.Fields {
			if !field.Required {
				continue
			}
			value := config[field.Key]
			delete(config, field.Key)
			if _, err := Open(kind.Type, config); err == nil || !strings.Contains(err.Error(), field.Label) {
				t.Errorf("%s without %s: %v", kind.Type, field.Key, err)
			}
			config[field.Key] = value
		}
	}
	if _, err := Open("route53", map[string]string{"access_key_id": "a"}); err == nil {
		t.Error("half of an AWS key was accepted")
	}
	if _, err := Open("ovh", map[string]string{"endpoint": "evil.example", "application_key": "a", "application_secret": "b", "consumer_key": "c"}); err == nil {
		t.Error("an unknown region was accepted")
	}
}

func TestOldHetznerTokenAsksForANewOne(t *testing.T) {
	_, err := Open(domain.DNSProviderTypeHetzner, map[string]string{"dns_api_token": "old"})
	if err == nil || !strings.Contains(err.Error(), "Hetzner Console") {
		t.Fatalf("got %v", err)
	}
}

func TestProviderIsRecognizedByItsNameServers(t *testing.T) {
	for server, want := range map[string]string{
		"dana.ns.cloudflare.com.": "cloudflare",
		"hydrogen.ns.hetzner.com": "hetzner",
		"root-dns.netcup.net":     "netcup",
		"ns1045.ui-dns.org":       "ionos",
		"dns106.ovh.net":          "ovh",
		"curitiba.ns.porkbun.com": "porkbun",
		"ns3.inwx.eu":             "inwx",
		"ns2.desec.org":           "desec",
		"ns-12-b.gandi.net":       "gandi",
		"ns-1024.awsdns-00.org":   "route53",
		"ns1.digitalocean.com":    "digitalocean",
		"ns1.example.net":         "",
		"notovh.net":              "",
	} {
		got, _ := ByNameServers([]string{server})
		if got.Type != want {
			t.Errorf("%s: got %q, want %q", server, got.Type, want)
		}
	}
}

func TestAnswersAreReadable(t *testing.T) {
	for text, want := range map[string]string{
		`status 403: {"success":false,"errors":[{"code":9109,"message":"Invalid access token"}],"result":null}`:            "Invalid access token",
		`Invalid http response status, {"status":"ERROR","message":"Invalid API key. (002)"} for endpoint /domain/listAll`: "Invalid API key. (002)",
		`unexpected status code 401: {"detail":"Invalid token."}`:                                                          "Invalid token.",
		`Unauthorized (401)`: "Unauthorized (401)",
		`map{broken`:         "map{broken",
		`got error status: HTTP 403: [{Code:9109 Message:Invalid access token ErrorChain:[]}]`: "Invalid access token",
	} {
		if got := spoken(text); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestCheckSignsInAndWrites(t *testing.T) {
	ctx := context.Background()
	zone := &fakeZone{}
	result := fakeClient("cloudflare", zone, []string{"example.org.", "example.com."}, nil).Check(ctx, []string{"home.example.org"})
	if result.Status != domain.DNSTestOK || !slices.Equal(result.Zones, []string{"example.com", "example.org"}) {
		t.Fatalf("got %+v", result)
	}
	if len(zone.records) != 0 {
		t.Fatalf("the test record stayed behind: %v", zone.lines())
	}

	refused := fakeClient("cloudflare", zone, nil, errors.New("invalid key s3cret-token")).Check(ctx, nil)
	if refused.Status != domain.DNSTestFailed || !strings.Contains(refused.Error, "does not accept") || strings.Contains(refused.Error, "s3cret") {
		t.Fatalf("got %+v", refused)
	}

	readOnly := fakeClient("cloudflare", &fakeZone{writeErr: errors.New("status 403")}, []string{"example.com"}, nil).Check(ctx, nil)
	if readOnly.Status != domain.DNSTestFailed || !strings.Contains(readOnly.Error, "Zone, DNS, Edit") || len(readOnly.Zones) != 1 {
		t.Fatalf("the missing permission is not named: %+v", readOnly)
	}

	blind := fakeClient("cloudflare", zone, nil, nil).Check(ctx, nil)
	if blind.Status != domain.DNSTestFailed || !strings.Contains(blind.Error, "no domain is visible") {
		t.Fatalf("got %+v", blind)
	}
}

func TestCheckEndsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	result := fakeClient("porkbun", &fakeZone{hang: true}, []string{"example.com"}, nil).Check(ctx, nil)
	if result.Status != domain.DNSTestUnreachable {
		t.Fatalf("got %+v", result)
	}
}

func TestCheckWithoutAList(t *testing.T) {
	kind, _ := TypeOf("duckdns")
	client := &Client{Type: kind, records: &fakeZone{}}
	if result := client.Check(context.Background(), []string{"example.com"}); result.Status != domain.DNSTestUnverified {
		t.Fatalf("got %+v", result)
	}
	if result := client.Check(context.Background(), []string{"example.com", "me.duckdns.org"}); result.Status != domain.DNSTestOK || !slices.Equal(result.Zones, []string{"me.duckdns.org"}) {
		t.Fatalf("got %+v", result)
	}

	kind, _ = TypeOf("netcup")
	client = &Client{Type: kind, records: &fakeZone{}, signIn: func(context.Context) error { return errors.New("wrong password") }}
	if result := client.Check(context.Background(), nil); result.Status != domain.DNSTestFailed {
		t.Fatalf("got %+v", result)
	}
}

func TestPointToNeverOverwritesByItself(t *testing.T) {
	ctx := context.Background()
	here := []netip.Addr{netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("2001:db8::5")}
	start := func() *fakeZone {
		return &fakeZone{records: []libdns.Record{
			libdns.Address{Name: "@", IP: netip.MustParseAddr("198.51.100.1")},
			libdns.Address{Name: "@", IP: netip.MustParseAddr("198.51.100.2")},
			libdns.CNAME{Name: "www", Target: "example.net."},
			libdns.TXT{Name: "@", Text: "v=spf1 -all"},
			libdns.Address{Name: "ready", IP: here[0]},
			libdns.Address{Name: "ready", IP: here[1]},
		}}
	}

	zone := start()
	before := zone.lines()
	client := fakeClient("cloudflare", zone, nil, nil)
	var conflict *ConflictError
	err := client.PointTo(ctx, "example.com", []string{"*.example.com", "example.com"}, here, false)
	if !errors.As(err, &conflict) || conflict.Name != "example.com" || len(conflict.Existing) != 2 {
		t.Fatalf("got %v", err)
	}
	if !slices.Equal(zone.lines(), before) {
		t.Fatalf("a refused change still wrote something: %v", zone.lines())
	}

	if err := client.PointTo(ctx, "example.com", []string{"*.example.com", "ready.example.com"}, here, false); err != nil {
		t.Fatal(err)
	}
	if got := zone.lines(); len(got) != len(before)+2 || !slices.Contains(got, "* A 203.0.113.5") {
		t.Fatalf("got %v", got)
	}

	for _, deleteAll := range []bool{false, true} {
		zone = start()
		zone.deleteAll = deleteAll
		if err := fakeClient("ionos", zone, nil, nil).PointTo(ctx, "example.com", []string{"example.com", "www.example.com"}, here, true); err != nil {
			t.Fatal(err)
		}
		got := zone.lines()
		if slices.ContainsFunc(got, func(line string) bool {
			return strings.Contains(line, "198.51.100") || strings.Contains(line, "CNAME")
		}) || !slices.Contains(got, "@ TXT v=spf1 -all") || !slices.Contains(got, "www AAAA 2001:db8::5") {
			t.Fatalf("got %v", got)
		}
	}
}

func TestFailedReplacementPutsTheOldRecordBack(t *testing.T) {
	zone := &failingOnce{fakeZone: fakeZone{records: []libdns.Record{libdns.Address{Name: "@", IP: netip.MustParseAddr("198.51.100.1")}}}}
	kind, _ := TypeOf("cloudflare")
	client := &Client{Type: kind, records: zone}
	if err := client.PointTo(context.Background(), "example.com", []string{"example.com"}, []netip.Addr{netip.MustParseAddr("203.0.113.5")}, true); err == nil {
		t.Fatal("expected the error of the provider")
	}
	if got := zone.lines(); !slices.Equal(got, []string{"@ A 198.51.100.1"}) {
		t.Fatalf("got %v", got)
	}
}

type failingOnce struct {
	fakeZone
	failed bool
}

func (f *failingOnce) AppendRecords(ctx context.Context, zone string, items []libdns.Record) ([]libdns.Record, error) {
	if !f.failed {
		f.failed = true
		return nil, errors.New("quota reached")
	}
	return f.fakeZone.AppendRecords(ctx, zone, items)
}

func TestInwxListsAllDomains(t *testing.T) {
	loggedIn := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		answer := map[string]any{"code": 1000, "resData": map[string]any{}}
		switch request.Method {
		case "account.login":
			if request.Params["pass"] != "right" {
				answer = map[string]any{"code": 2200, "msg": "Authentication error"}
				break
			}
			loggedIn = true
			http.SetCookie(w, &http.Cookie{Name: "domrobot", Value: "session"})
		case "nameserver.list":
			if _, err := r.Cookie("domrobot"); err != nil {
				answer = map[string]any{"code": 2002, "msg": "not signed in"}
				break
			}
			answer["resData"] = map[string]any{"count": 2, "domains": []map[string]string{{"domain": "example.com"}, {"domain": "example.org"}}}
		case "account.logout":
			loggedIn = false
			answer["code"] = 1500
		}
		_ = json.NewEncoder(w).Encode(answer)
	}))
	defer server.Close()

	names, err := inwxZones(server.URL, map[string]string{"username": "u", "password": "right"})(context.Background())
	if err != nil || !slices.Equal(names, []string{"example.com", "example.org"}) || loggedIn {
		t.Fatalf("names %v, error %v, still signed in %v", names, err, loggedIn)
	}
	if _, err := inwxZones(server.URL, map[string]string{"username": "u", "password": "wrong"})(context.Background()); err == nil || !strings.Contains(err.Error(), "Authentication error") {
		t.Fatalf("got %v", err)
	}
}

func TestCloudflareReadsEveryPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"errors":[{"code":9109,"message":"Invalid access token"}]}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result":      []map[string]string{{"name": "page" + r.URL.Query().Get("page") + ".example"}},
			"result_info": map[string]int{"total_pages": 2},
		})
	}))
	defer server.Close()

	names, err := cloudflareZones(server.URL, "key")(context.Background())
	if err != nil || !slices.Equal(names, []string{"page1.example", "page2.example"}) {
		t.Fatalf("got %v %v", names, err)
	}
	if _, err := cloudflareZones(server.URL, "other")(context.Background()); err == nil || !strings.Contains(err.Error(), "Invalid access token") {
		t.Fatalf("got %v", err)
	}
}

func TestShortTTLIsRaisedWhereTheProviderNeedsIt(t *testing.T) {
	zone := &fakeZone{}
	if _, err := fakeClient("gandi", zone, nil, nil).AppendRecords(context.Background(), "example.com", []libdns.Record{libdns.TXT{Name: "x", Text: "y", TTL: time.Minute}}); err != nil {
		t.Fatal(err)
	}
	if ttl := zone.records[0].RR().TTL; ttl != 5*time.Minute {
		t.Fatalf("got %s", ttl)
	}
}
