package http

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestReportedNetworks(t *testing.T) {
	got := reportedNetworks([]string{"192.168.1.7/24", "192.168.1.0/24", "10.0.0.0/8", "0.0.0.0/0", "8.8.8.0/24", "fd00::/64", "home"})
	if got != "192.168.1.0/24,10.0.0.0/8" {
		t.Fatalf("got %q", got)
	}
}

func TestOnlyAFreshHandshakeCountsAsConnected(t *testing.T) {
	hub := newHub(t).on()
	_, token := hub.installToken(`{"name":"home"}`)
	machine := hub.enroll(token, "")
	id := machine.Node.ID
	beat := func(body string) {
		t.Helper()
		if status := hub.agent(http.MethodPost, fmt.Sprintf("/nodes/%d/heartbeat", id), machine.HeartbeatToken, body, nil); status != http.StatusOK {
			t.Fatalf("heartbeat: %d", status)
		}
	}
	expect := func(step, status, problem string) {
		t.Helper()
		if node := hub.node(id); node.Status != domain.NodeStatusOnline || node.TunnelStatus != status || node.TunnelProblem != problem {
			t.Fatalf("%s: %s, %s, %q", step, node.Status, node.TunnelStatus, node.TunnelProblem)
		}
	}
	expect("only enrolled", "inactive", "missing")

	stored, _ := hub.nodes.GetByID(context.Background(), id)
	stored.WGPublicKey, stored.WGTunnelIP = "bm9kZQ==", "10.42.0.2"
	if err := hub.nodes.Update(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	beat(`{}`)
	expect("never a handshake", "provisioned", "blocked")

	at := func(age time.Duration) string { return time.Now().Add(-age).UTC().Format(time.RFC3339) }
	beat(`{"tunnel_status":"connected","wg_last_handshake":"` + at(time.Minute) + `"}`)
	expect("old agent, fresh", "connected", "")
	beat(`{"tunnel_status":"connected","wg_last_handshake":"` + at(time.Hour) + `"}`)
	expect("old agent, long ago", "stale", "blocked")

	beat(`{"wg_handshake_age_seconds":20,"wg_last_handshake":"` + at(time.Hour) + `","local_networks":["192.168.1.0/24","8.8.8.0/24"],"platform":"docker"}`)
	expect("wrong clock on the node", "connected", "")
	if node := hub.node(id); node.LocalNetworks != "192.168.1.0/24" || node.Platform != "docker" {
		t.Fatalf("networks %q, platform %q", node.LocalNetworks, node.Platform)
	}
	beat(`{"wg_handshake_age_seconds":600}`)
	expect("new agent, long ago", "stale", "blocked")

	hub.change(func(settings *domain.AppSettings) { settings.TunnelEnabled = false })
	expect("tunnel off", "stale", "off")
}

func TestUpdateClient(t *testing.T) {
	hub := newHub(t).on()
	var home, office domain.Node
	hub.call(http.MethodPost, "/nodes", `{"name":"home","status":"unknown","advertised_subnets":"192.168.1.0/24"}`, &home)
	hub.call(http.MethodPost, "/nodes", `{"name":"office","status":"unknown","advertised_subnets":"10.9.0.0/16"}`, &office)
	var created clientConfigResponse
	if status := hub.call(http.MethodPost, "/clients", fmt.Sprintf(`{"name":"Phone","allowed_node_ids":[%d]}`, home.ID), &created); status != http.StatusCreated {
		t.Fatalf("create: %d", status)
	}
	path := fmt.Sprintf("/clients/%d", created.Client.ID)
	var updated domain.Client
	if status := hub.call(http.MethodPatch, path, `{"name":"Phone Lena"}`, &updated); status != http.StatusOK || updated.Name != "Phone Lena" || updated.Outdated {
		t.Fatalf("rename: %d %+v", status, updated)
	}
	if status := hub.call(http.MethodPatch, path, fmt.Sprintf(`{"allowed_node_ids":[%d,%d]}`, home.ID, office.ID), &updated); status != http.StatusOK || !updated.Outdated {
		t.Fatalf("add a node: %d %+v", status, updated)
	}
	var devices []domain.Client
	if hub.call(http.MethodGet, "/clients", "", &devices); len(devices) != 1 || !devices[0].Outdated {
		t.Fatalf("list: %+v", devices)
	}
	if status := hub.call(http.MethodPatch, path, fmt.Sprintf(`{"allowed_node_ids":[%d],"networks":["10.9.0.0/16"]}`, home.ID), nil); status != http.StatusBadRequest {
		t.Fatalf("network of another node: %d", status)
	}
	if status := hub.call(http.MethodPost, path+"/rotate", "", nil); status != http.StatusOK {
		t.Fatalf("rotate: %d", status)
	}
	if hub.call(http.MethodGet, "/clients", "", &devices); devices[0].Outdated {
		t.Fatal("a new config is already outdated")
	}
	if status := hub.call(http.MethodPatch, "/clients/99", `{"name":"x"}`, nil); status != http.StatusNotFound {
		t.Fatalf("missing device: %d", status)
	}
}
