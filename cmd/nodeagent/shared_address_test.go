package main

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestSharedAddressIsSeenOnTheWayToTheHub(t *testing.T) {
	for name, tc := range map[string]struct {
		hops []string
		want bool
	}{
		"own address":     {[]string{"172.17.0.1", "192.168.1.1", "203.0.113.1"}, false},
		"carrier NAT":     {[]string{"192.168.1.1", "100.64.0.1", "203.0.113.1"}, true},
		"DS-Lite":         {[]string{"192.168.1.1", "192.0.0.1"}, true},
		"nobody answered": {nil, false},
	} {
		var hops []netip.Addr
		for _, hop := range tc.hops {
			hops = append(hops, netip.MustParseAddr(hop))
		}
		if got := crossesCarrier(hops); got != tc.want {
			t.Errorf("%s: got %t", name, got)
		}
	}
}

func TestHeartbeatTellsAboutASharedAddress(t *testing.T) {
	got := make(chan string, 2)
	hub := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got <- r.URL.RequestURI() }))
	t.Cleanup(hub.Close)
	client := &hubClient{http: hub.Client(), api: hub.URL}
	for shared, want := range map[bool]string{false: "/api/v1/nodes/7/heartbeat", true: "/api/v1/nodes/7/heartbeat?shared_address=1"} {
		if err := client.heartbeat(t.Context(), &agentState{NodeID: 7}, heartbeatPayload{}, shared); err != nil {
			t.Fatal(err)
		}
		if address := <-got; address != want {
			t.Errorf("shared %t: got %s", shared, address)
		}
	}
}
