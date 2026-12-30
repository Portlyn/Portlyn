package domain

import "testing"

func TestResolveNodeTarget(t *testing.T) {
	node := uint(7)
	withNode := func(id uint, tunnelIP string) Service {
		return Service{ID: id, NodeID: &node, Node: &Node{ID: node, WGTunnelIP: tunnelIP}}
	}
	cases := []struct {
		name    string
		service Service
		target  string
		url     string
		host    string
	}{
		{"port", withNode(3, "10.42.0.3"), "http://gitea.lan:3000/", "http://10.42.0.3:20003/", "10.42.0.3:3000"},
		{"default port", withNode(4, "10.42.0.3"), "https://nas.lan/ui", "https://10.42.0.3:20004/ui", "10.42.0.3"},
		{"no tunnel ip", withNode(5, ""), "http://gitea.lan:3000/", "", ""},
		{"no node", Service{ID: 6}, "http://gitea.lan:3000/", "", ""},
	}
	for _, tc := range cases {
		got, ok := ResolveNodeTarget(tc.service, tc.target)
		if ok != (tc.url != "") || got.URL != tc.url || got.Host != tc.host {
			t.Errorf("%s: got %+v, %v", tc.name, got, ok)
		}
	}
}

func TestServiceTunnelPortStaysBelowPortForwards(t *testing.T) {
	for _, id := range []uint{1, 39999, 40000, 123456} {
		if port := ServiceTunnelPort(id); port < 20000 || port >= 60000 {
			t.Errorf("service %d got tunnel port %d", id, port)
		}
	}
	if ServiceTunnelPort(1) == ServiceTunnelPort(2) {
		t.Error("two services share a tunnel port")
	}
}
