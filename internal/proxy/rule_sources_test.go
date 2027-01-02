package proxy

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/limits"
	"portlyn/internal/routing"
)

type fakeNetworks map[uint]string

func (f fakeNetworks) Contains(id uint, addr netip.Addr) bool { return f[id] == addr.String() }

const (
	fromHome    = "203.0.113.7"
	fromFrance  = "203.0.113.5"
	fromUnknown = "198.51.100.9"
	fromLAN     = "192.168.1.4"
)

func ruleChecker(places fakePlaces) limits.Checker {
	return limits.Checker{Places: places, Networks: fakeNetworks{3: fromHome}}
}

func TestRulesKnowCountryOperatorAndNamedNetwork(t *testing.T) {
	checker := ruleChecker(fakePlaces{
		fromHome:   {Country: "DE", ASN: 3320},
		fromFrance: {Country: "FR", ASN: 64500},
	})
	for name, tc := range map[string]struct {
		action  string
		sources []string
		matches []string
	}{
		"a country":                       {domain.AccessRuleDeny, []string{"country:FR"}, []string{fromFrance}},
		"written in lower case":           {domain.AccessRuleDeny, []string{"country:fr"}, []string{fromFrance}},
		"an operator":                     {domain.AccessRuleDeny, []string{"as:3320"}, []string{fromHome}},
		"a named network":                 {domain.AccessRuleAllow, []string{"network:3"}, []string{fromHome}},
		"a network without address":       {domain.AccessRuleAllow, []string{"network:4"}, nil},
		"one of several places":           {domain.AccessRuleAllow, []string{"network:3", "country:FR"}, []string{fromHome, fromFrance}},
		"a country without one operator":  {domain.AccessRuleAllow, []string{"country:FR", "!as:64500"}, nil},
		"refuse all but a country":        {domain.AccessRuleDeny, []string{"!country:DE"}, []string{fromFrance, fromUnknown}},
		"ask all but a country":           {domain.AccessRuleAuthenticate, []string{"!country:DE"}, []string{fromFrance, fromUnknown}},
		"let in all but a country":        {domain.AccessRuleAllow, []string{"!country:FR"}, []string{fromHome, fromLAN}},
		"let in all but an operator":      {domain.AccessRuleAllow, []string{"!as:64500"}, []string{fromHome, fromLAN}},
		"refuse all but a named network":  {domain.AccessRuleDeny, []string{"!network:3"}, []string{fromFrance, fromUnknown, fromLAN}},
		"refuse all but an unknown place": {domain.AccessRuleDeny, []string{"!network:4"}, []string{fromHome, fromFrance, fromUnknown, fromLAN}},
	} {
		rules, err := compileAccessRules([]domain.AccessRule{{Action: tc.action, Sources: tc.sources}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := map[string]bool{}
		for _, address := range tc.matches {
			want[address] = true
		}
		for _, address := range []string{fromHome, fromFrance, fromUnknown, fromLAN} {
			rule, undecided := matchAccessRule(checker, rules, ruleRequest{Addr: netip.MustParseAddr(address), Path: "/"})
			if (rule != nil) != want[address] || undecided {
				t.Errorf("%s: %s matches %v, want %v", name, address, rule != nil, want[address])
			}
		}
	}
}

func TestRulesWithoutCountryDatabaseStayClosed(t *testing.T) {
	rules, err := compileAccessRules([]domain.AccessRule{
		{Name: "home country", Action: domain.AccessRuleAllow, Sources: []string{"country:DE"}},
		{Name: "elsewhere", Action: domain.AccessRuleAuthenticate, Sources: []string{"!country:DE"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := ruleRequest{Addr: netip.MustParseAddr(fromFrance), Path: "/"}
	checker := ruleChecker(nil)
	if rule, undecided := matchAccessRule(checker, rules, request); !undecided || rule.Name != "elsewhere" {
		t.Fatalf("got %+v, undecided %v", rule, undecided)
	}
	checker.GeoIPFailOpen = true
	if rule, undecided := matchAccessRule(checker, rules, request); undecided || rule != nil {
		t.Fatalf("got %+v, undecided %v", rule, undecided)
	}
	request.Addr = netip.MustParseAddr(fromLAN)
	checker.GeoIPFailOpen = false
	if rule, undecided := matchAccessRule(checker, rules, request); undecided || rule != nil {
		t.Fatalf("local addresses are in no country, got %+v", rule)
	}
}

func TestRulesByMethod(t *testing.T) {
	rule := func(action string, methods ...string) compiledAccessRule {
		out, err := compileAccessRules([]domain.AccessRule{{Action: action, Methods: methods}})
		if err != nil {
			t.Fatal(err)
		}
		return out[0]
	}
	read, noDelete := rule(domain.AccessRuleAllow, "GET"), rule(domain.AccessRuleDeny, "DELETE")
	for name, tc := range map[string]struct {
		method, override string
		upgrade          string
		read, noDelete   bool
	}{
		"get":                    {method: "GET", read: true},
		"head counts as get":     {method: "HEAD", read: true},
		"post":                   {method: "POST"},
		"a WebSocket may write":  {method: "GET", upgrade: "websocket"},
		"delete":                 {method: "DELETE", noDelete: true},
		"get that means delete":  {method: "GET", override: "DELETE", noDelete: true},
		"post that means delete": {method: "POST", override: "delete", noDelete: true},
	} {
		req := httptest.NewRequest(tc.method, "/", nil)
		if tc.upgrade != "" {
			req.Header.Set("Upgrade", tc.upgrade)
		}
		if tc.override != "" {
			req.Header.Set("X-HTTP-Method-Override", tc.override)
		}
		request := fromHomeAsked(req)
		if got := read.matches(limits.Checker{}, request) == yes; got != tc.read {
			t.Errorf("%s: the rule for reading matches %v", name, got)
		}
		if got := noDelete.matches(limits.Checker{}, request) == yes; got != tc.noDelete {
			t.Errorf("%s: the rule against deleting matches %v", name, got)
		}
	}

	readOnly, changesFree := rule(domain.AccessRuleDeny, changingMethods...), rule(domain.AccessRuleAllow, changingMethods...)
	for method, refused := range map[string]bool{"GET": false, "PROPFIND": false, "PUT": true, "MOVE": true, "MKCOL": true} {
		request := fromHomeAsked(httptest.NewRequest(method, "/", nil))
		if got := readOnly.matches(limits.Checker{}, request) == yes; got != refused {
			t.Errorf("%s: the rule against changes matches %v", method, got)
		}
		if got := changesFree.matches(limits.Checker{}, request) == yes; got != (method == "PUT") {
			t.Errorf("%s: the rule for changes matches %v", method, got)
		}
	}
	underscores := httptest.NewRequest("GET", "/", nil)
	underscores.Header["X_Http_Method_Override"] = []string{"DELETE"}
	if request := fromHomeAsked(underscores); noDelete.matches(limits.Checker{}, request) != yes || read.matches(limits.Checker{}, request) == yes {
		t.Error("a method override with underscores was not seen")
	}
	if _, err := compileAccessRules([]domain.AccessRule{{Action: domain.AccessRuleDeny, Methods: []string{"READ"}}}); err == nil {
		t.Error("an unknown method was accepted")
	}
}

func fromHomeAsked(r *http.Request) ruleRequest {
	return ruleRequest{Addr: netip.MustParseAddr(fromHome), Path: "/", Methods: requestMethods(r)}
}

func TestRuleSourcesAreChecked(t *testing.T) {
	for _, source := range []string{"country:XX", "country:", "as:0", "as:telekom", "network:home", "network:0", "Home"} {
		if _, _, err := parseRuleSources([]string{source}); err == nil {
			t.Errorf("%s was accepted", source)
		}
	}
	for given, want := range map[string]string{"country:de": "country:DE", "!Country:de": "!country:DE", "AS:AS3320": "as:3320", "10.0.0.0/8": "10.0.0.0/8"} {
		if got := NormalizeRuleSource(given); got != want {
			t.Errorf("%s became %s", given, got)
		}
	}
}

func TestRulesOfTheServiceGroupComeAfterTheOwn(t *testing.T) {
	config := protectedRoute(echo(t))
	config.EffectivePolicy.AccessMode = domain.AccessModePublic
	config.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleAllow, Paths: []string{"/own"}}}
	config.InheritedFromGroup = &domain.ServiceGroup{ID: 5, Name: "Family", AccessRules: domain.AccessRuleList{{Action: domain.AccessRuleDeny, Paths: []string{"/own", "/shared"}}}}
	gate := newGate(t, ManagerOptions{}, config)
	for path, want := range map[string]int{"/own": 200, "/shared": 403, "/": 200} {
		if rec := gate.serve(http.MethodGet, "https://wiki.other.test"+path, nil); rec.Code != want {
			t.Errorf("%s: got %d, want %d", path, rec.Code, want)
		}
	}
}

func TestProxyRefusesWhileARuleCannotBeDecided(t *testing.T) {
	config := protectedRoute(echo(t))
	config.EffectivePolicy.AccessMode = domain.AccessModePublic
	config.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleAuthenticate, Sources: []string{"!country:DE"}}}
	gate := newGate(t, ManagerOptions{}, config)
	if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestProxyFollowsANamedNetwork(t *testing.T) {
	config := protectedRoute(echo(t))
	config.EffectivePolicy.AccessMode = domain.AccessModePublic
	config.AllowCIDRs = []string{"network:3"}
	home := fakeNetworks{}
	gate := newGate(t, ManagerOptions{Limits: limits.Checker{Networks: home}}, config)
	serve := func() int { return gate.serve(http.MethodGet, "https://wiki.other.test/", nil).Code }
	if got := serve(); got != http.StatusForbidden {
		t.Fatalf("before the address is known: got %d", got)
	}
	home[3] = "203.0.113.5"
	if got := serve(); got != http.StatusOK {
		t.Fatalf("from the named network: got %d", got)
	}
}

func TestBrokenNetworkListClosesTheService(t *testing.T) {
	config := protectedRoute(echo(t))
	config.EffectivePolicy.AccessMode = domain.AccessModePublic
	config.AllowCIDRs = []string{"network:Home"}
	if rec := newGate(t, ManagerOptions{}, config).serve(http.MethodGet, "https://wiki.other.test/", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestOwnAPILearnsThatTheClientIsNotKnown(t *testing.T) {
	received := make(chan string, 1)
	api := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { received <- r.Header.Get("X-Portlyn-Unknown-Client") }))
	defer api.Close()
	manager := NewManager(newFakeRoutingStore([]routing.RouteConfig{}...), nil, nil, nil, nil, nil, nil, ManagerOptions{
		AdminHost: "hub.example.com", AdminAPITargetURL: api.URL, TrustedProxyCIDRs: []string{"10.10.11.14/32"},
	})
	for name, tc := range map[string]struct{ peer, header, want string }{
		"direct":          {"203.0.113.5:5000", "", ""},
		"trusted proxy":   {"10.10.11.14:5000", "Cf-Connecting-Ip", ""},
		"untrusted proxy": {"203.0.113.5:5000", "Cf-Connecting-Ip", "1"},
	} {
		req := httptest.NewRequest(http.MethodPost, "http://hub.example.com/api/v1/nodes/1/heartbeat", nil)
		req.RemoteAddr = tc.peer
		req.Header.Set("X-Portlyn-Unknown-Client", "")
		if tc.header != "" {
			req.Header.Set(tc.header, "77.67.9.200")
		}
		manager.Handler().ServeHTTP(httptest.NewRecorder(), req)
		if got := <-received; got != tc.want {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

var _ limits.Places = fakePlaces(map[string]geoip.Place{})
