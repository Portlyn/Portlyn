package domain

import "testing"

func TestTheServiceDecidesAboutItsFirstTarget(t *testing.T) {
	node := uint(7)
	service := Service{ID: 3, TargetURL: "http://10.0.0.1:80", Targets: []ServiceTarget{
		{ID: 1, URL: "http://10.0.0.1:80", MAC: "00:11:22:33:44:55", TunnelPort: 20003},
		{ID: 2, URL: "http://10.0.0.2:80", NodeID: &node, Node: &Node{ID: node, WGTunnelIP: "10.42.0.3"}},
	}}
	if got := service.AllTargets(); got[0].MAC == "" || service.OnlyNode() != nil {
		t.Fatalf("%+v", got)
	}
	service.TargetURL = "http://10.0.0.1:8080"
	if got := service.AllTargets(); got[0].URL != service.TargetURL || got[0].MAC == "" {
		t.Fatalf("another port is still the same machine: %+v", got[0])
	}
	service.TargetURL = "http://10.0.0.9"
	if got := service.AllTargets(); got[0].URL != service.TargetURL || got[0].MAC != "" || service.Targets[0].MAC == "" {
		t.Fatalf("the packet would wake the wrong machine: %+v", got[0])
	}
}

func TestEveryTargetHasItsOwnPortOnTheNode(t *testing.T) {
	node := uint(7)
	service := Service{ID: 3, NodeID: &node, Node: &Node{ID: node, WGTunnelIP: "10.42.0.3"}, TargetURL: "http://10.0.0.1"}
	target := ServiceTarget{ID: 12, URL: "http://10.0.0.2:81/ui", NodeID: &node, Node: service.Node}
	got, ok := ResolveNodeTarget(service.At(target), target.URL)
	if !ok || got.URL != "http://10.42.0.3:10012/ui" || got.Host != "10.42.0.3:81" {
		t.Fatalf("%+v %v", got, ok)
	}
	if port := (ServiceTarget{ID: 123456}).Port(); port < 10000 || port >= serviceTunnelPortFirst {
		t.Fatalf("port %d belongs to something else", port)
	}
	if NodeWakePort >= targetTunnelPortFirst {
		t.Fatal("a target could take the port for wake-up orders")
	}
}
