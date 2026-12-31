package proxy

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func TestVisitorsBehindOneAddressAreNoticed(t *testing.T) {
	type visitors struct {
		address  func(i int) string
		programs int
		count    int
		header   string
	}
	always := func(address string) func(int) string { return func(int) string { return address } }
	for name, tc := range map[string]struct {
		visitors
		trusted []string
		want    string
	}{
		"container network":           {visitors{always("172.17.0.1"), 1, 20, ""}, nil, "172.17.0.1"},
		"too few":                     {visitors{always("172.17.0.1"), 1, 19, ""}, nil, ""},
		"proxy without a header":      {visitors{always("192.168.1.9"), 5, 20, ""}, nil, "192.168.1.9"},
		"trusted proxy, no header":    {visitors{always("192.168.1.9"), 5, 20, ""}, []string{"192.168.1.9/32"}, "192.168.1.9"},
		"trusted proxy with a header": {visitors{always("192.168.1.9"), 5, 20, "203.0.113.5"}, []string{"192.168.1.9/32"}, ""},
		"unknown proxy with a header": {visitors{always("192.168.1.9"), 5, 20, "203.0.113.5"}, nil, ""},
		"one person at home":          {visitors{always("192.168.1.9"), 4, 200, ""}, nil, ""},
		"one address of the internet": {visitors{always("203.0.113.5"), 9, 200, ""}, nil, ""},
		"others too": {visitors{func(i int) string {
			if i%5 == 0 {
				return "203.0.113.5"
			}
			return "172.17.0.1"
		}, 9, 200, ""}, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			manager := NewManager(newFakeRoutingStore(protectedRoute(echo(t))), nil, nil, nil, nil, nil, nil, ManagerOptions{TrustedProxyCIDRs: tc.trusted, ContainerGateway: netip.MustParseAddr("172.17.0.1")})
			for i := range tc.count {
				r := httptest.NewRequest(http.MethodGet, "https://unknown.test/", nil)
				r.RemoteAddr = tc.address(i) + ":4000"
				r.Header.Set("User-Agent", fmt.Sprintf("Browser/%d", i%tc.programs))
				if tc.header != "" {
					r.Header.Set("X-Forwarded-For", tc.header)
				}
				manager.Handler().ServeHTTP(httptest.NewRecorder(), r)
			}
			address, container := manager.HiddenVisitors()
			got := ""
			if address.IsValid() {
				got = address.String()
			}
			if got != tc.want || container != (tc.want == "172.17.0.1") {
				t.Fatalf("got %q, container %t", got, container)
			}
		})
	}
}

func TestAQuietHourKeepsWhatWasNoticed(t *testing.T) {
	watch := hiddenVisitors{gateway: netip.MustParseAddr("172.17.0.1")}
	now := time.Now()
	visit := func(address string, times int) {
		for range times {
			watch.observe(netip.MustParseAddr(address), "", now)
		}
	}
	visit("172.17.0.1", 30)
	now = now.Add(time.Hour)
	visit("172.17.0.1", 1)
	if watch.current() != watch.gateway {
		t.Fatal("forgotten after a break")
	}
	visit("203.0.113.5", 30)
	if watch.current().IsValid() {
		t.Fatal("it was put right")
	}
}
