package http

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func (h *hubFixture) revoke(id uint) {
	h.t.Helper()
	if status := h.call(http.MethodDelete, fmt.Sprintf("/nodes/%d/wg-tunnel", id), "", nil); status != http.StatusNoContent {
		h.t.Fatalf("revoke: %d", status)
	}
}

func TestOldCommandsDoNotUndoARevocation(t *testing.T) {
	hub := newHub(t).on()
	_, shared := hub.installToken(`{"name":"several","single_use":false}`)
	machine := hub.enroll(shared, "")
	_, waiting := hub.installToken(fmt.Sprintf(`{"node_id":%d}`, machine.Node.ID))
	hub.revoke(machine.Node.ID)

	if again := hub.enroll(shared, machine.HeartbeatToken); again.Node.ID == machine.Node.ID {
		t.Fatal("the revoked machine took its node back with the command it already had")
	}
	if status := hub.agent(http.MethodPost, "/nodes/enroll", "", `{"token":"`+waiting+`","name":"machine"}`, nil); status != http.StatusUnauthorized {
		t.Fatalf("a command from before the revocation still works: %d", status)
	}

	_, fresh := hub.installToken(`{"name":"home"}`)
	if again := hub.enroll(fresh, machine.HeartbeatToken); again.Node.ID != machine.Node.ID {
		t.Fatalf("a new command made node %d", again.Node.ID)
	}
}

func TestSilentNodeIsNotConnected(t *testing.T) {
	hub := newHub(t).on()
	_, token := hub.installToken(`{"name":"home"}`)
	node, _ := hub.nodes.GetByID(context.Background(), hub.enroll(token, "").Node.ID)
	past := time.Now().Add(-time.Hour).UTC()
	node.WGPublicKey, node.WGTunnelIP = "bm9kZQ==", "10.42.0.2"
	node.LastHeartbeatAt, node.WGLastHandshake = &past, &past
	if err := hub.nodes.Update(context.Background(), node); err != nil {
		t.Fatal(err)
	}
	if got := hub.node(node.ID); got.TunnelStatus != domain.TunnelStatusStale {
		t.Fatalf("a node that is gone for an hour is %q", got.TunnelStatus)
	}
	var settings tunnelStatusResponse
	if hub.call(http.MethodGet, "/tunnel/settings", "", &settings); settings.ConnectedPeerCount != 0 {
		t.Fatalf("%d connected", settings.ConnectedPeerCount)
	}
}

func TestChangingTheNodesOfADeviceKeepsItsLimits(t *testing.T) {
	hub := newHub(t).on()
	var home domain.Node
	hub.call(http.MethodPost, "/nodes", `{"name":"home","status":"unknown","advertised_subnets":"192.168.1.0/24,192.168.5.0/24"}`, &home)
	var created clientConfigResponse
	if status := hub.call(http.MethodPost, "/clients", fmt.Sprintf(`{"name":"Phone","allowed_node_ids":[%d],"networks":["192.168.5.0/24"]}`, home.ID), &created); status != http.StatusCreated {
		t.Fatalf("create: %d", status)
	}
	path := fmt.Sprintf("/clients/%d", created.Client.ID)
	var updated domain.Client
	if status := hub.call(http.MethodPatch, path, fmt.Sprintf(`{"allowed_node_ids":[%d]}`, home.ID), &updated); status != http.StatusOK || updated.Networks != "192.168.5.0/24" {
		t.Fatalf("the device may now reach %q: %d", updated.Networks, status)
	}
	if status := hub.call(http.MethodPatch, path, fmt.Sprintf(`{"allowed_node_ids":[%d],"networks":[]}`, home.ID), &updated); status != http.StatusOK || updated.Networks != "" {
		t.Fatalf("lifting the limit: %d %q", status, updated.Networks)
	}
}
