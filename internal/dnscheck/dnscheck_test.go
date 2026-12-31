package dnscheck

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type fakeSystem struct {
	servers   map[string][]string
	addresses map[string][]string
	down      bool
}

func (f *fakeSystem) LookupNS(_ context.Context, name string) ([]*net.NS, error) {
	if f.down {
		return nil, &net.DNSError{Err: "timeout", IsTimeout: true}
	}
	var out []*net.NS
	for _, host := range f.servers[clean(name)] {
		out = append(out, &net.NS{Host: host + "."})
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
	}
	return out, nil
}

func (f *fakeSystem) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	if f.down {
		return nil, &net.DNSError{Err: "timeout", IsTimeout: true}
	}
	var out []netip.Addr
	for _, value := range f.addresses[clean(host)] {
		out = append(out, netip.MustParseAddr(value))
	}
	if len(out) == 0 {
		return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
	}
	return out, nil
}

// testResolver knows the zones example.com and example.net. The local resolver
// answers home.example.com with an address that only exists at home.
func testResolver() (*Resolver, *atomic.Int64) {
	asked := &atomic.Int64{}
	records := map[string][]string{
		"example.com":        {"A 203.0.113.5", "AAAA 2001:db8::5"},
		"home.example.com":   {"A 203.0.113.5"},
		"old.example.com":    {"A 198.51.100.7"},
		"www.example.com":    {"CNAME target.example.net"},
		"loop.example.com":   {"CNAME loop.example.com"},
		"cdn.example.com":    {"A 104.16.1.1"},
		"inside.example.com": {"A 192.168.1.4"},
		"target.example.net": {"A 203.0.113.5"},
	}
	resolver := NewResolver()
	resolver.system = &fakeSystem{
		servers: map[string][]string{"example.com": {"ns1.host.test"}, "example.net": {"ns1.host.test"}},
		addresses: map[string][]string{
			"ns1.host.test":    {"192.0.2.53"},
			"home.example.com": {"192.168.1.4"},
			"lonely.test.org":  {"198.51.100.9"},
		},
	}
	resolver.apex = func(_ context.Context, name string) (string, error) {
		for _, zone := range []string{"example.com", "example.net"} {
			if name == zone || strings.HasSuffix(name, "."+zone) {
				return zone + ".", nil
			}
		}
		return "", errors.New("could not find the start of authority")
	}
	resolver.query = func(_ context.Context, _ netip.Addr, name string, kind uint16) (*dns.Msg, error) {
		asked.Add(1)
		answer := new(dns.Msg)
		answer.Authoritative = true
		found, ok := records[clean(name)]
		if !ok {
			answer.Rcode = dns.RcodeNameError
		}
		for _, line := range found {
			record, err := dns.NewRR(dns.Fqdn(name) + " 60 IN " + line + map[bool]string{true: ".", false: ""}[line[0] == 'C'])
			if err != nil {
				return nil, err
			}
			if record.Header().Rrtype == kind || record.Header().Rrtype == dns.TypeCNAME {
				answer.Answer = append(answer.Answer, record)
			}
		}
		return answer, nil
	}
	return resolver, asked
}

func TestAddressesComeFromTheNameServersOfTheDomain(t *testing.T) {
	resolver, asked := testResolver()
	ctx := context.Background()
	for name, want := range map[string]string{
		"example.com":       "203.0.113.5 2001:db8::5",
		"home.example.com":  "203.0.113.5",
		"WWW.example.com.":  "203.0.113.5",
		"lonely.test.org":   "198.51.100.9",
		"gone.example.com":  "none",
		"loop.example.com":  "none",
		"nowhere.other.org": "none",
	} {
		items, err := resolver.Addresses(ctx, name)
		got := ""
		for i, item := range items {
			if i > 0 {
				got += " "
			}
			got += item.String()
		}
		if errors.Is(err, ErrNoRecord) {
			got = "none"
		} else if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != want {
			t.Errorf("%s leads to %q, want %q", name, got, want)
		}
	}

	before := asked.Load()
	if _, err := resolver.Addresses(ctx, "gone.example.com"); !errors.Is(err, ErrNoRecord) || asked.Load() != before {
		t.Errorf("a fresh answer was asked for again: %v", err)
	}
	resolver.Forget("gone.example.com")
	if _, err := resolver.Addresses(ctx, "gone.example.com"); !errors.Is(err, ErrNoRecord) || asked.Load() == before {
		t.Errorf("after Forget nobody was asked: %v", err)
	}

	zone, servers, err := resolver.Zone(ctx, "a.b.example.com")
	if err != nil || zone != "example.com" || !slices.Equal(servers, []string{"ns1.host.test"}) {
		t.Errorf("zone %q %v %v", zone, servers, err)
	}
}

func TestZoneIsReadFromEveryAnswer(t *testing.T) {
	answer := new(dns.Msg)
	answer.Rcode = dns.RcodeServerFailure
	answer.Ns = []dns.RR{&dns.SOA{Hdr: dns.RR_Header{Name: "Example.com.", Rrtype: dns.TypeSOA}}}
	if got := zoneIn(answer, "nope.example.com"); got != "example.com" {
		t.Errorf("got %q", got)
	}
	// The alias www.example.org leads into the zone example.com.
	if got := zoneIn(answer, "www.example.org"); got != "" {
		t.Errorf("a foreign zone was taken: %q", got)
	}
}

func TestNameServersThatAnswer(t *testing.T) {
	resolver, _ := testResolver()
	if got := resolver.NameServers(context.Background(), "photos.example.com"); !slices.Equal(got, []string{"192.0.2.53:53"}) {
		t.Errorf("got %v", got)
	}
	resolver.query = func(context.Context, netip.Addr, string, uint16) (*dns.Msg, error) { return nil, errors.New("blocked") }
	if got := resolver.NameServers(context.Background(), "photos.example.com"); len(got) != 0 {
		t.Errorf("got %v", got)
	}
}

func TestSilenceIsNotAMissingRecord(t *testing.T) {
	resolver, _ := testResolver()
	resolver.system = &fakeSystem{down: true}
	if _, err := resolver.Addresses(context.Background(), "example.com"); err == nil || errors.Is(err, ErrNoRecord) {
		t.Fatalf("got %v", err)
	}
}

func testChecker(hints Hints, own ...string) (*Checker, *[]string) {
	resolver, _ := testResolver()
	tried := []string{}
	checker := NewChecker("secret", func(context.Context) Hints { return hints })
	checker.Resolver = resolver
	checker.own = func() []netip.Addr {
		var out []netip.Addr
		for _, value := range own {
			out = append(out, netip.MustParseAddr(value))
		}
		return out
	}
	checker.reach = func(_ context.Context, name string, address netip.Addr) bool {
		tried = append(tried, name)
		return address.String() == "198.51.100.7"
	}
	return checker, &tried
}

func TestCheckTellsWhereANameLeads(t *testing.T) {
	ctx := context.Background()
	checker, _ := testChecker(Hints{Hosts: []string{"https://example.com", "127.0.0.1:51820"}}, "10.0.0.4", "100.64.0.9")
	for name, want := range map[string]State{
		"home.example.com":   StateHere,
		"www.example.com":    StateHere,
		"gone.example.com":   StateMissing,
		"cdn.example.com":    StateCloudflare,
		"inside.example.com": StatePrivate,
		"lonely.test.org":    StateElsewhere,
	} {
		if got := checker.Check(ctx, name); got.State != want {
			t.Errorf("%s is %s, want %s", name, got.State, want)
		}
	}
}

func TestAnAnswerFromTheHubRevealsItsAddress(t *testing.T) {
	ctx := context.Background()
	checker, tried := testChecker(Hints{}, "192.168.1.4")
	if public, _ := checker.Public(ctx); len(public) != 0 {
		t.Fatalf("a private address was taken for a public one: %v", public)
	}
	if got := checker.Check(ctx, "old.example.com"); got.State != StateHere || !got.Reached {
		t.Fatalf("got %+v", got)
	}
	if public, fixed := checker.Public(ctx); fixed || len(public) != 1 || public[0].String() != "198.51.100.7" {
		t.Fatalf("got %v", public)
	}
	count := len(*tried)
	checker.Check(ctx, "example.com")
	checker.Check(ctx, "example.com")
	if len(*tried) != count+2 {
		t.Fatalf("the same address was tried again at once: %v", *tried)
	}
}

func TestTheEnteredAddressWins(t *testing.T) {
	checker, _ := testChecker(Hints{Fixed: []string{"198.51.100.99"}, Hosts: []string{"example.com"}}, "203.0.113.5")
	public, fixed := checker.Public(context.Background())
	if !fixed || len(public) != 1 || public[0].String() != "198.51.100.99" {
		t.Fatalf("got %v %v", public, fixed)
	}
}

func TestAServerWithAPublicAddressDoesNotAskItsName(t *testing.T) {
	checker, _ := testChecker(Hints{Hosts: []string{"https://example.com"}}, "10.0.0.4", "198.51.100.20")
	if public, _ := checker.Public(context.Background()); len(public) != 1 || public[0].String() != "198.51.100.20" {
		t.Fatalf("got %v", public)
	}
	if got := checker.Check(context.Background(), "example.com"); got.State != StateElsewhere {
		t.Fatalf("the name still leads to the old server, but is %s", got.State)
	}
}

func TestAddressesForNewRecords(t *testing.T) {
	parse := func(values ...string) (out []netip.Addr) {
		for _, value := range values {
			out = append(out, netip.MustParseAddr(value))
		}
		return out
	}
	for _, tc := range []struct {
		public []netip.Addr
		fixed  bool
		want   []netip.Addr
	}{
		{parse("203.0.113.5", "2001:db8::5"), false, parse("203.0.113.5", "2001:db8::5")},
		{parse("203.0.113.5", "2001:db8::5", "2001:db8::6"), false, parse("203.0.113.5")},
		{parse("2001:db8::5"), false, nil},
		{parse("2001:db8::5"), true, parse("2001:db8::5")},
		{nil, false, nil},
	} {
		if got := ForRecords(tc.public, tc.fixed); !slices.Equal(got, tc.want) {
			t.Errorf("%v %v: got %v, want %v", tc.public, tc.fixed, got, tc.want)
		}
	}
}

func TestReachOnlyBelievesTheOwnHub(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	own, other := NewReach("secret"), NewReach("other")
	serve := func(handler http.Handler) (netip.Addr, string) {
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		parsed, _ := url.Parse(server.URL)
		return netip.MustParseAddr(parsed.Hostname()), parsed.Port()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	address, port := serve(own.Handler(next))
	if !own.try(ctx, "photos.example.com", address, port) {
		t.Error("the own answer was not accepted")
	}
	if other.try(ctx, "photos.example.com", address, port) {
		t.Error("the answer of another hub was accepted")
	}
	address, port = serve(next)
	if own.try(ctx, "photos.example.com", address, port) {
		t.Error("another server was taken for the hub")
	}

	recorder := httptest.NewRecorder()
	own.Handler(next).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, reachPath+"short", nil))
	if recorder.Code != http.StatusTeapot {
		t.Errorf("a request that is no question was answered with %d", recorder.Code)
	}
}
