package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/tunnel"
)

// fakeHub has the API and the tunnel of a hub for one node.
type fakeHub struct {
	t      *testing.T
	server *httptest.Server
	tunnel *tunnel.Server
	keys   tunnel.KeyPair
	port   int

	mu         sync.Mutex
	old        bool
	tokens     map[string]uint
	credential map[uint]string
	nodeKey    string
	revoked    bool
	targets    []targetSpec
	seen       map[string]int
	heartbeats []map[string]any
	enrolledAs []string
}

func freePort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

func newFakeHub(t *testing.T) *fakeHub {
	t.Helper()
	keys, err := tunnel.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	hub := &fakeHub{t: t, keys: keys, tunnel: tunnel.NewServer(tunnel.ServerOptions{}), tokens: map[string]uint{}, credential: map[uint]string{}, seen: map[string]int{}}
	hub.server = httptest.NewServer(http.HandlerFunc(hub.serve))
	t.Cleanup(hub.server.Close)
	t.Cleanup(hub.tunnel.Stop)
	hub.listen(freePort(t))
	return hub
}

func (h *fakeHub) listen(port int) {
	h.t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	h.port = port
	if err := h.tunnel.Apply(&domain.AppSettings{TunnelEnabled: true, TunnelServerPrivateKey: h.keys.PrivateKey, TunnelServerTunnelIP: "10.42.0.1", TunnelCIDR: "10.42.0.0/16", TunnelListenPort: port}); err != nil {
		h.t.Fatal(err)
	}
	h.applyLocked()
}

func (h *fakeHub) applyLocked() {
	var peers []tunnel.PeerSpec
	if h.nodeKey != "" {
		peers = append(peers, tunnel.PeerSpec{PublicKey: h.nodeKey, AllowedIPs: []string{"10.42.0.2/32"}})
	}
	if err := h.tunnel.ApplyPeerSpecs(peers); err != nil {
		h.t.Error(err)
	}
}

func (h *fakeHub) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	refuse := func(status int, code string) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": code}})
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	step := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	h.seen[step]++
	credential := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if step == "enroll" {
		h.enrolledAs = append(h.enrolledAs, credential)
		token := body["token"].(string)
		id, ok := h.tokens[token]
		if !ok {
			refuse(http.StatusUnauthorized, "invalid_enrollment_token")
			return
		}
		delete(h.tokens, token)
		h.credential[id] = fmt.Sprintf("credential-%s", token)
		h.nodeKey, h.revoked = "", false
		_ = json.NewEncoder(w).Encode(map[string]any{"node": map[string]any{"id": id}, "heartbeat_token": h.credential[id]})
		return
	}
	var id uint
	_, _ = fmt.Sscanf(r.URL.Path, "/api/v1/nodes/%d/", &id)
	if h.credential[id] == "" || h.credential[id] != credential {
		refuse(http.StatusUnauthorized, "unauthorized")
		return
	}
	info := tunnelInfo{PublicKey: h.nodeKey, Revoked: h.revoked, TunnelIP: "10.42.0.2", ServerPublicKey: h.keys.PublicKey, ServerEndpoint: fmt.Sprintf("127.0.0.1:%d", h.port), AllowedIPs: []string{"10.42.0.0/16"}}
	switch step {
	case "wg-bootstrap":
		if h.revoked {
			refuse(http.StatusForbidden, "tunnel_revoked")
			return
		}
		h.nodeKey = body["public_key"].(string)
		h.applyLocked()
		_ = json.NewEncoder(w).Encode(bootstrapResponse{TunnelIP: info.TunnelIP, ServerPublicKey: info.ServerPublicKey, ServerEndpoint: info.ServerEndpoint, ServerTunnelIP: "10.42.0.1", AllowedIPs: info.AllowedIPs, Keepalive: 5})
	case "tunnel-targets":
		answer := targetsResponse{Targets: h.targets, ServerTunnelIP: "10.42.0.1", Tunnel: &info}
		if h.old {
			answer.Tunnel = nil
		}
		_ = json.NewEncoder(w).Encode(answer)
	case "heartbeat":
		h.heartbeats = append(h.heartbeats, body)
		_, _ = w.Write([]byte("{}"))
	}
}

func (h *fakeHub) with(change func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	change()
}

// machine keeps what stays on disk between two starts of the agent.
type machine struct {
	t     *testing.T
	hub   *fakeHub
	state agentState
	token string
	mu    sync.Mutex
}

func (m *machine) start() (stop func()) {
	m.t.Helper()
	saved := m.saved()
	a := &agent{
		hub:        &hubClient{http: m.hub.server.Client(), api: m.hub.server.URL},
		name:       "machine",
		version:    "1.8.0",
		token:      func() (string, error) { return m.token, nil },
		retryStart: time.Millisecond,
		state:      &saved,
		peers:      &peerPolicy{},
		commands:   make(chan string, 4),
		store: func(next *agentState) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.state = *next
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.run(ctx, time.Hour, time.Hour) }()
	stopped := sync.OnceFunc(func() {
		cancel()
		if err := <-done; err != nil {
			m.t.Errorf("agent: %v", err)
		}
	})
	m.t.Cleanup(stopped)
	return stopped
}

// install runs the agent until the machine has its place and stops it again.
func (m *machine) install() {
	m.t.Helper()
	stop := m.start()
	eventually(m.t, "the installation", 5*time.Second, func() bool {
		saved := m.saved()
		return saved.provisioned()
	})
	stop()
}

func (m *machine) saved() agentState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

func eventually(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *fakeHub) waitForTunnel() {
	h.t.Helper()
	eventually(h.t, "the tunnel", 10*time.Second, func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.nodeKey != "" && !h.tunnel.PeerHandshakes()[h.nodeKey].IsZero()
	})
}

func (h *fakeHub) tell(command string) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.tunnel.Tell(ctx, "10.42.0.2", command); err != nil {
		h.t.Fatalf("tell the node to %s: %v", command, err)
	}
}

func TestAgentFollowsTheHubWithinASecond(t *testing.T) {
	target, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	hub := newFakeHub(t)
	hub.tokens["FIRST"] = 1
	node := &machine{t: t, hub: hub, token: "FIRST"}
	node.start()
	hub.waitForTunnel()
	eventually(t, "the first poll", time.Second, func() (ok bool) {
		hub.with(func() { ok = hub.seen["tunnel-targets"] > 0 })
		return ok
	})

	hub.with(func() { hub.targets = []targetSpec{{ListenPort: 20001, LocalAddr: target.Addr().String()}} })
	hub.tell(tunnel.CommandRefresh)
	eventually(t, "the new service", time.Second, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		conn, err := hub.tunnel.DialContext(ctx, "tcp", "10.42.0.2:20001")
		if err == nil {
			_ = conn.Close()
		}
		return err == nil
	})

	hub.with(func() { hub.port = freePort(t) })
	hub.tell(tunnel.CommandRefresh)
	hub.listen(hub.port)
	hub.waitForTunnel()
	if got := node.saved().ServerEndpoint; got != fmt.Sprintf("127.0.0.1:%d", hub.port) {
		t.Fatalf("the node still uses %s", got)
	}
	wakePort := fmt.Sprintf("http://10.42.0.2:%d/find", domain.NodeWakePort)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DialContext: hub.tunnel.DialContext, DisableKeepAlives: true}}
	if resp, err := client.Post(wakePort, "application/json", strings.NewReader(`{"host":"127.0.0.1"}`)); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("the node does not take orders to wake machines: %v %v", resp, err)
	}

	hub.tell(tunnel.CommandRemoved)
	eventually(t, "the node to stop", 3*time.Second, func() bool { return node.saved().Removed })
	if saved := node.saved(); saved.HeartbeatToken != "" || saved.WGPrivateKey != "" {
		t.Fatalf("a deleted node kept its secrets: %+v", saved)
	}
}

func TestAgentTakesANewInstallCommand(t *testing.T) {
	hub := newFakeHub(t)
	hub.tokens["FIRST"] = 1
	node := &machine{t: t, hub: hub, token: "FIRST"}
	node.install()
	hub.tokens["SECOND"] = 7
	node.token = "SECOND"
	node.start()
	eventually(t, "the new place", 5*time.Second, func() bool { return node.saved().NodeID == 7 && node.saved().TunnelIP != "" })
	hub.waitForTunnel()
	if got := hub.enrolledAs; len(got) != 2 || got[1] != "credential-FIRST" {
		t.Fatalf("the hub cannot recognize the machine: %q", got)
	}
}

func TestAgentTriesAUsedTokenOnlyOnce(t *testing.T) {
	hub := newFakeHub(t)
	hub.tokens["FIRST"] = 1
	node := &machine{t: t, hub: hub, token: "FIRST"}
	node.install()
	hub.heartbeats = nil
	// Written by an agent before 1.8.
	node.state.TokenHash = ""
	for range 2 {
		stop := node.start()
		hub.waitForTunnel()
		eventually(t, "the poll", time.Second, func() (ok bool) {
			hub.with(func() { ok = len(hub.heartbeats) > 0; hub.heartbeats = nil })
			return ok
		})
		stop()
	}
	if hub.seen["enroll"] != 2 || node.saved().NodeID != 1 {
		t.Fatalf("%d enrollments, node %d", hub.seen["enroll"], node.saved().NodeID)
	}
}

func TestAgentLeavesAnOldHubAlone(t *testing.T) {
	hub := newFakeHub(t)
	hub.old = true
	hub.tokens["FIRST"] = 1
	node := &machine{t: t, hub: hub, token: "FIRST"}
	node.install()
	node.state.TokenHash = ""
	node.token, hub.tokens["SEVERAL"], hub.heartbeats = "SEVERAL", 2, nil
	node.start()
	eventually(t, "a heartbeat", 5*time.Second, func() (ok bool) {
		hub.with(func() { ok = len(hub.heartbeats) > 0 })
		return ok
	})
	hub.with(func() {
		if hub.seen["enroll"] != 1 {
			t.Errorf("the update made a second node out of the machine")
		}
		for _, field := range []string{"wg_handshake_age_seconds", "local_networks", "platform"} {
			if _, ok := hub.heartbeats[len(hub.heartbeats)-1][field]; ok {
				t.Errorf("an old hub refuses heartbeats with %s", field)
			}
		}
	})
}

func TestAgentEnrollsAgainWhenTheHubForgotIt(t *testing.T) {
	for name, forget := range map[string]func(*fakeHub){
		"credentials": func(hub *fakeHub) { hub.credential = map[uint]string{} },
		"tunnel":      func(hub *fakeHub) { hub.nodeKey, hub.revoked = "", true },
	} {
		t.Run(name, func(t *testing.T) {
			hub := newFakeHub(t)
			hub.tokens["FIRST"] = 1
			node := &machine{t: t, hub: hub, token: "FIRST"}
			node.install()
			forget(hub)
			polls := hub.seen["tunnel-targets"]
			stop := node.start()
			eventually(t, "the refusal", 5*time.Second, func() (ok bool) {
				hub.with(func() { ok = hub.seen["tunnel-targets"] > polls })
				return ok
			})
			stop()
			if hub.seen["enroll"] != 1 || hub.seen["wg-bootstrap"] != 1 {
				t.Fatalf("the node came back by itself: %v", hub.seen)
			}
			hub.tokens["SECOND"] = 1
			node.token = "SECOND"
			node.start()
			eventually(t, "the new enrollment", 5*time.Second, func() bool { return node.saved().HeartbeatToken == "credential-SECOND" })
			hub.waitForTunnel()
		})
	}
}

func TestDeletedNodeStaysSilentUntilItIsInstalledAgain(t *testing.T) {
	hub := newFakeHub(t)
	node := &machine{t: t, hub: hub, token: "FIRST", state: agentState{Removed: true, TokenHash: hashToken("FIRST")}}
	stop := node.start()
	time.Sleep(100 * time.Millisecond)
	stop()
	if len(hub.seen) != 0 {
		t.Fatalf("a deleted node still calls the hub: %v", hub.seen)
	}
	hub.tokens["SECOND"] = 3
	node.token = "SECOND"
	node.start()
	hub.waitForTunnel()
	if saved := node.saved(); saved.NodeID != 3 || saved.Removed {
		t.Fatalf("state %+v", saved)
	}
}
