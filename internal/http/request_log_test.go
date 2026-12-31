package http

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/monitor"
	"portlyn/internal/traffic"
)

func withRequestLog(t *testing.T) (*geoServer, *accesslog.Recorder) {
	t.Helper()
	g := newGeoServer(t)
	recorder, err := accesslog.New(accesslog.Options{Dir: t.TempDir(), Settings: RequestLogRules(g.appSettings)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(recorder.Close)
	g.SetAccessLog(recorder)
	return g, recorder
}

func TestLiveAnswersWithTheNextRequest(t *testing.T) {
	g, recorder := withRequestLog(t)
	var first, second accessLogResponse
	g.send("GET", "/access-logs", "", &first)
	if !first.Enabled || first.Newest == "" || len(first.Items) != 0 {
		t.Fatalf("%+v", first)
	}
	go func() {
		time.Sleep(50 * time.Millisecond)
		recorder.Record(accesslog.Entry{Time: time.Now(), Path: "/other", Method: "GET"})
		time.Sleep(50 * time.Millisecond)
		recorder.Record(accesslog.Entry{Time: time.Now(), Path: "/new", Method: "POST"})
	}()
	began := time.Now()
	g.send("GET", "/access-logs?method=POST&wait=20&after="+first.Newest, "", &second)
	if len(second.Items) != 1 || second.Items[0].Path != "/new" || time.Since(began) > 10*time.Second {
		t.Fatalf("%+v after %s", second, time.Since(began))
	}
}

func TestAnExportCannotRunFormulas(t *testing.T) {
	g, recorder := withRequestLog(t)
	recorder.Record(accesslog.Entry{Time: time.Now(), Host: "app.example.com", Path: "/a", Status: 200, UserAgent: `=HYPERLINK("https://evil.example")`, Way: "key", KeyName: "=1+1"})
	recorder.Record(accesslog.Entry{Time: time.Now(), Host: "app.example.com", Path: "/b", Status: 500})
	for range 100 {
		if len(recorder.List(accesslog.Filter{}, 10)) == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	req := httptest.NewRequest("GET", "/api/v1/access-logs/export?status=2xx", nil)
	req.Header.Set("Authorization", "Bearer "+g.token)
	rec := httptest.NewRecorder()
	g.Router().ServeHTTP(rec, req)
	rows, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(rows) != 2 {
		t.Fatalf("%q %v", rows, err)
	}
	column := func(name string) string { return rows[1][slices.Index(rows[0], name)] }
	if column("Path") != "/a" || column("Let in by") != "key" || column("Key") != "'=1+1" || !strings.HasPrefix(column("Browser"), "'=HYPERLINK") {
		t.Fatalf("%q", rows)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), ".csv") {
		t.Fatal("the browser would not save it")
	}
}

func TestRequestLogSettingsApplyRightAway(t *testing.T) {
	g, recorder := withRequestLog(t)
	var got requestLogSettings
	g.send("GET", "/settings/request-log", "", &got)
	if !got.Enabled || got.Days != 7 || got.Addresses != "full" || got.TrafficLimitGB != 0 {
		t.Fatalf("%+v", got)
	}
	if status := g.send("PATCH", "/settings/request-log", `{"enabled":false,"days":30,"addresses":"short","traffic_limit_gb":2000}`, &got); status != http.StatusOK {
		t.Fatal(status)
	}
	if got.Enabled || got.Days != 30 || got.Addresses != "short" || got.TrafficLimitGB != 2000 || recorder.Enabled() {
		t.Fatalf("%+v, recording %v", got, recorder.Enabled())
	}
	for _, body := range []string{`{"days":0}`, `{"days":400}`, `{"addresses":"some"}`, `{"traffic_limit_gb":-1}`} {
		if status := g.send("PATCH", "/settings/request-log", body, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d", body, status)
		}
	}
}

func (g *geoServer) service(name string) *domain.Service {
	g.t.Helper()
	site := &domain.Domain{Name: name + ".example.com", Type: "root"}
	if err := g.domains.Create(context.Background(), site); err != nil {
		g.t.Fatal(err)
	}
	item := &domain.Service{Name: name, DomainID: site.ID, Path: "/", TargetURL: "http://127.0.0.1:9000", TLSMode: "offload", Enabled: true}
	if err := g.services.Create(context.Background(), item); err != nil {
		g.t.Fatal(err)
	}
	return item
}

func TestTrafficListsWhatExists(t *testing.T) {
	g := newGeoServer(t)
	item := g.service("photos")
	counter := traffic.NewCounter(traffic.Options{Store: g.traffic, Key: []byte("key")})
	for _, address := range []string{"198.51.100.1", "198.51.100.1", "198.51.100.2"} {
		counter.Request(accesslog.Entry{ServiceID: item.ID, Outcome: "proxied", Status: 200, RemoteAddr: address, Bytes: 1000, Country: "FR"})
	}
	counter.Request(accesslog.Entry{ServiceID: item.ID + 9, Outcome: "proxied", Status: 200, RemoteAddr: "198.51.100.3", Bytes: 50})
	counter.Request(accesslog.Entry{Outcome: "not_found", Status: 404, RemoteAddr: "198.51.100.4", Bytes: 7})
	if err := counter.Save(context.Background()); err != nil {
		t.Fatal(err)
	}
	var all, one trafficResponse
	g.send("GET", "/traffic", "", &all)
	if len(all.Hours) != 1 || all.Hours[0].Requests != 4 || all.DailyVisitors != 3 || all.Month == nil || all.Month.Bytes != 3057 {
		t.Fatalf("%+v %+v", all, all.Month)
	}
	if len(all.Services) != 1 || all.Services[0].Name != "photos" || all.Services[0].Bytes != 3000 || len(all.Countries) != 1 || all.Countries[0].Name != "FR" {
		t.Fatalf("%+v", all)
	}
	g.send("GET", "/traffic?service_id="+strconv.FormatUint(uint64(item.ID), 10)+"&since="+time.Now().Add(-7*24*time.Hour).UTC().Format(time.RFC3339), "", &one)
	if len(one.Hours) != 1 || one.Hours[0].Requests != 3 || one.DailyVisitors != 2 || one.Month != nil {
		t.Fatalf("%+v", one)
	}
	if status := g.send("GET", "/traffic?service_id=1%20or%201", "", nil); status != http.StatusBadRequest {
		t.Fatal(status)
	}
}

func TestBlockingAnAddressEverywhere(t *testing.T) {
	g, recorder := withRequestLog(t)
	first, second := g.service("photos"), g.service("files")
	port := &domain.PortForward{Name: "game", Protocol: "tcp", ListenPort: 25565, PortCount: 1, TargetHost: "192.168.1.5", TargetPort: 25565, Enabled: true}
	if err := g.portForwards.Create(context.Background(), port); err != nil {
		t.Fatal(err)
	}
	recorder.Record(accesslog.Entry{Time: time.Now(), RemoteAddr: "198.51.100.1", Outcome: "denied", Reason: "blocked_country", ServiceID: first.ID})
	refused := func() refusedAddress {
		t.Helper()
		for range 100 {
			var out struct{ Items []refusedAddress }
			if g.send("GET", "/traffic/refused", "", &out); len(out.Items) == 1 {
				return out.Items[0]
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("the address is not listed")
		return refusedAddress{}
	}
	if got := refused(); got.Blocked || got.Address != "198.51.100.1" || got.ServiceName != "photos" {
		t.Fatalf("%+v", got)
	}
	lists := func() (out []string) {
		for _, id := range []uint{first.DomainID, second.DomainID} {
			item, err := g.domains.GetByID(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, item.IPBlocklist...)
		}
		item, err := g.portForwards.GetByID(context.Background(), port.ID)
		if err != nil {
			t.Fatal(err)
		}
		return append(out, item.IPBlocklist...)
	}
	for range 2 {
		if status := g.send("POST", "/blocked-addresses", `{"address":"198.51.100.1"}`, nil); status != http.StatusOK {
			t.Fatal(status)
		}
	}
	if got := lists(); !slices.Equal(got, []string{"198.51.100.1", "198.51.100.1", "198.51.100.1"}) || !refused().Blocked {
		t.Fatalf("%v", got)
	}
	if status := g.send("DELETE", "/blocked-addresses?address=198.51.100.1", "", nil); status != http.StatusOK || len(lists()) != 0 {
		t.Fatalf("%d %v", status, lists())
	}

	for address, want := range map[string]int{
		"203.0.113.7":     http.StatusConflict, // the admin
		"203.0.113.0/24":  http.StatusConflict,
		"192.0.2.1":       http.StatusConflict, // the proxy in front
		"0.0.0.0/0":       http.StatusBadRequest,
		"198.51.0.0/16":   http.StatusBadRequest,
		"127.0.0.1":       http.StatusBadRequest,
		"example.com":     http.StatusBadRequest,
		"198.51.100.0/24": http.StatusOK,

		"::ffff:203.0.113.0/120": http.StatusBadRequest,
	} {
		if status := g.send("POST", "/blocked-addresses", `{"address":"`+address+`"}`, nil); status != want {
			t.Errorf("%s: %d, want %d", address, status, want)
		}
	}

	// Addresses in the tunnel go to other devices and nodes later.
	settings, err := g.appSettings.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.TunnelEnabled, settings.TunnelCIDR = true, "10.42.0.0/16"
	if err := g.appSettings.Upsert(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"10.42.0.7", "10.42.1.0/24"} {
		if status := g.send("POST", "/blocked-addresses", `{"address":"`+address+`"}`, nil); status != http.StatusConflict {
			t.Errorf("%s: %d", address, status)
		}
	}
	if refused().InTunnel {
		t.Error("an address outside counts as one in the tunnel")
	}
	settings.TunnelCIDR = "198.51.100.0/24"
	if err := g.appSettings.Upsert(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	if !refused().InTunnel {
		t.Error("the address in the tunnel is offered for blocking")
	}
	if status := g.send("DELETE", "/blocked-addresses?address=198.51.100.1", "", nil); status != http.StatusConflict {
		t.Errorf("still blocked by the network, but %d", status)
	}

	ctx := context.Background()
	node := &domain.Node{Name: "nas"}
	bad, office := &domain.NamedNetwork{Name: "Scanners", Kind: domain.NetworkKindAddresses, Addresses: domain.JSONStringSlice{"192.0.2.128/25"}}, &domain.NamedNetwork{Name: "Office", Kind: domain.NetworkKindAddresses, Addresses: domain.JSONStringSlice{"198.18.0.0/24"}}
	for _, item := range []any{node, bad, office} {
		if err := g.db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := g.namedNetworks.SaveNodeAddress(ctx, domain.NodeAddress{NodeID: node.ID, Source: domain.NodeAddressTunnel, Family: 4, Address: "198.18.1.9", SeenAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := g.networks.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	for address, owner := range map[string]string{"198.18.0.7": "the network Office", "198.18.1.9": "the node nas", "198.18.1.0/24": "the node nas", "192.168.7.1": "a private network"} {
		var refused struct {
			Error struct{ Code, Message string }
		}
		if status := g.send("POST", "/blocked-addresses", `{"address":"`+address+`"}`, &refused); status != http.StatusConflict || refused.Error.Code != "own_network" || refused.Error.Message != address+" belongs to "+owner {
			t.Errorf("%s: %d %+v", address, status, refused.Error)
		}
	}
	if status := g.send("POST", "/blocked-addresses", `{"address":"198.18.0.7","own":true}`, nil); status != http.StatusOK {
		t.Errorf("with consent: %d", status)
	}
	before := lists()
	ref := limits.NetworkRef(bad.ID)
	for _, id := range []uint{first.DomainID, second.DomainID} {
		if err := g.db.Model(&domain.Domain{}).Where("id = ?", id).Update("ip_blocklist", domain.JSONStringSlice{ref}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := g.db.Model(port).Update("ip_blocklist", domain.JSONStringSlice{ref}).Error; err != nil {
		t.Fatal(err)
	}
	if status := g.send("POST", "/blocked-addresses", `{"address":"192.0.2.200"}`, nil); status != http.StatusOK || !slices.Equal(lists(), []string{ref, ref, ref}) {
		t.Errorf("a named network has it already: %d %v, was %v", status, lists(), before)
	}
	if status := g.send("DELETE", "/blocked-addresses?address=192.0.2.200", "", nil); status != http.StatusConflict {
		t.Errorf("no longer blocked: %d", status)
	}
}

func TestBlockingSeveralAddressesAtOnce(t *testing.T) {
	g := newGeoServer(t)
	item := g.service("photos")
	var running sync.WaitGroup
	for i := range 8 {
		running.Go(func() {
			g.send("POST", "/blocked-addresses", fmt.Sprintf(`{"address":"198.51.100.%d"}`, i+1), nil)
		})
	}
	running.Wait()
	site, err := g.domains.GetByID(context.Background(), item.DomainID)
	if err != nil || len(site.IPBlocklist) != 8 {
		t.Fatalf("%v %v", site.IPBlocklist, err)
	}
}

func TestTheMonthlyLimitWarnsTwice(t *testing.T) {
	g := newGeoServer(t)
	ctx, now := context.Background(), time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	settings, err := g.appSettings.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state := func(used int64, at time.Time) string {
		t.Helper()
		if used > 0 {
			if err := g.traffic.Add(ctx, []domain.TrafficHour{{Hour: now.Unix() / 3600, Kind: domain.TrafficPort, Target: "1", BytesOut: used * gigabyte}}, nil); err != nil {
				t.Fatal(err)
			}
		}
		checks, err := g.trafficChecks(ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		out := ""
		for _, check := range checks {
			switch {
			case check.OK:
				out += "ok "
			case check.Settling:
				out += "quiet "
			default:
				_, message := alert(monitor.Event{Check: check}, 0)
				out += message + " "
			}
		}
		return strings.TrimSpace(out)
	}
	if got := state(70, now); got != "" {
		t.Fatalf("no limit, but %q", got)
	}
	settings.TrafficLimitGB = 100
	if err := g.appSettings.Upsert(ctx, settings); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		more int64
		at   time.Time
		want string
	}{
		{0, now, "ok ok"},
		{10, now, "This month's traffic reached 80% of the limit of 100 GB. ok"},
		{25, now, "quiet This month's traffic went over the limit of 100 GB."},
		{0, now.Add(24 * time.Hour), "ok ok"},
	} {
		if got := state(step.more, step.at); got != step.want {
			t.Errorf("%q, want %q", got, step.want)
		}
	}
}

func TestViewersSeeNoRequests(t *testing.T) {
	g := newGeoServer(t)
	hash, err := cheapHash("StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}
	viewer := &domain.User{Email: "lena@example.com", PasswordHash: hash, Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
	if err := g.users.Create(context.Background(), viewer); err != nil {
		t.Fatal(err)
	}
	var login struct{ Token string }
	csrf := mustIssueCSRFToken(t, g.Server)
	req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(`{"email":"lena@example.com","password":"StrongPass123!"}`))
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	g.Router().ServeHTTP(rec, req)
	if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil || login.Token == "" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	g.token = login.Token
	for _, call := range []string{"GET /access-logs", "GET /access-logs/export", "GET /traffic", "GET /traffic/refused", "POST /blocked-addresses", "DELETE /blocked-addresses", "GET /settings/request-log", "PATCH /settings/request-log"} {
		method, path, _ := strings.Cut(call, " ")
		if status := g.send(method, path, "{}", nil); status != http.StatusForbidden {
			t.Errorf("%s: %d", call, status)
		}
	}
}
