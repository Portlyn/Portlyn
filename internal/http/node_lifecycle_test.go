package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/tunnel"
)

// hubFixture is a hub with a running tunnel and an admin.
type hubFixture struct {
	*Server
	t       *testing.T
	admin   string
	port    int
	browser string
}

func newHub(t *testing.T) *hubFixture {
	t.Helper()
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) { cfg.NodeOfflineAfter = 2 * time.Minute })
	t.Cleanup(cleanup)
	hub := tunnel.NewServer(tunnel.ServerOptions{})
	server.tunnel = tunnel.NewManager(server.nodes, server.clients, server.appSettings)
	server.tunnel.SetPeople(server.users)
	server.tunnel.AttachServer(hub)
	t.Cleanup(hub.Stop)
	server.lookupHost = func(context.Context, string) ([]netip.Addr, error) { return nil, errors.New("no such host") }
	server.inContainer = false
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	_ = conn.Close()
	return &hubFixture{Server: server, t: t, port: port, admin: loginAsAdmin(t, server, "nodes@example.com", "StrongPass123!")}
}

// on turns the tunnel on, reachable from this machine.
func (h *hubFixture) on() *hubFixture {
	h.t.Helper()
	endpoint, enabled := fmt.Sprintf("127.0.0.1:%d", h.port), true
	if _, err := h.tunnel.UpdateSettings(context.Background(), tunnel.SettingsChange{Enabled: &enabled, Endpoint: &endpoint, ListenPort: &h.port}); err != nil {
		h.t.Fatal(err)
	}
	return h
}

func (h *hubFixture) call(method, path, body string, out any) int {
	h.t.Helper()
	req := httptest.NewRequest(method, "https://portlyn.example.com/api/v1"+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	csrf := mustIssueCSRFToken(h.t, h.Server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	if h.browser != "" {
		req.Header.Set("X-Forwarded-Host", h.browser)
	}
	return h.serve(req, h.admin, out)
}

func (h *hubFixture) agent(method, path, credential, body string, out any) int {
	h.t.Helper()
	req := httptest.NewRequest(method, "https://portlyn.example.com/api/v1"+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	return h.serve(req, credential, out)
}

func (h *hubFixture) serve(req *http.Request, credential string, out any) int {
	h.t.Helper()
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: decode %q: %v", req.Method, req.URL.Path, rec.Body.String(), err)
		}
	}
	return rec.Code
}

type apiFailure struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type enrolled struct {
	Node           domain.Node `json:"node"`
	HeartbeatToken string      `json:"heartbeat_token"`
}

func (h *hubFixture) installToken(body string) (id uint, token string) {
	h.t.Helper()
	var created struct {
		ID    uint   `json:"id"`
		Token string `json:"token"`
	}
	if status := h.call(http.MethodPost, "/node-enrollment-tokens", body, &created); status != http.StatusCreated {
		h.t.Fatalf("create install command: %d", status)
	}
	return created.ID, created.Token
}

func (h *hubFixture) enroll(token, credential string) enrolled {
	h.t.Helper()
	var result enrolled
	if status := h.agent(http.MethodPost, "/nodes/enroll", credential, `{"token":"`+token+`","name":"machine"}`, &result); status != http.StatusCreated {
		h.t.Fatalf("enroll: %d", status)
	}
	return result
}

func (h *hubFixture) node(id uint) domain.Node {
	h.t.Helper()
	var node domain.Node
	if status := h.call(http.MethodGet, fmt.Sprintf("/nodes/%d", id), "", &node); status != http.StatusOK {
		h.t.Fatalf("get node: %d", status)
	}
	return node
}

// connect brings up the tunnel of an enrolled machine and returns the commands
// that the hub sends it.
func (h *hubFixture) connect(machine enrolled) <-chan string {
	h.t.Helper()
	keys, err := tunnel.GenerateKeyPair()
	if err != nil {
		h.t.Fatal(err)
	}
	var boot struct {
		TunnelIP        string   `json:"tunnel_ip"`
		ServerPublicKey string   `json:"server_public_key"`
		ServerEndpoint  string   `json:"server_endpoint"`
		PresharedKey    string   `json:"preshared_key"`
		AllowedIPs      []string `json:"allowed_ips"`
	}
	path := fmt.Sprintf("/nodes/%d/wg-bootstrap", machine.Node.ID)
	if status := h.agent(http.MethodPost, path, machine.HeartbeatToken, `{"public_key":"`+keys.PublicKey+`"}`, &boot); status != http.StatusOK {
		h.t.Fatalf("bootstrap: %d", status)
	}
	client := tunnel.NewClient(tunnel.ClientOptions{
		PrivateKey: keys.PrivateKey, ServerPublicKey: boot.ServerPublicKey, ServerEndpoint: boot.ServerEndpoint,
		PresharedKey: boot.PresharedKey, TunnelIP: netip.MustParseAddr(boot.TunnelIP), AllowedIPs: boot.AllowedIPs,
	})
	if err := client.Start(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(client.Stop)
	listener, err := client.ListenTCP(tunnel.ControlPort)
	if err != nil {
		h.t.Fatal(err)
	}
	commands := make(chan string, 8)
	go tunnel.ServeControl(listener, func(netip.Addr) bool { return true }, func(command string) { commands <- command })
	deadline := time.Now().Add(10 * time.Second)
	for h.tunnel.PeerHandshakes()[keys.PublicKey].IsZero() {
		if time.Now().After(deadline) {
			h.t.Fatal("no handshake")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return commands
}

func (h *hubFixture) expect(commands <-chan string, want string) {
	h.t.Helper()
	select {
	case got := <-commands:
		if got != want {
			h.t.Fatalf("the hub sent %q instead of %q", got, want)
		}
	case <-time.After(time.Second):
		h.t.Fatalf("the hub did not send %q within a second", want)
	}
}

func TestHubTellsNodesAboutChangesWithinASecond(t *testing.T) {
	hub := newHub(t).on()
	_, token := hub.installToken(`{"name":"home"}`)
	machine := hub.enroll(token, "")
	commands := hub.connect(machine)
	targets := fmt.Sprintf("/nodes/%d/tunnel-targets?port_forwards=1", machine.Node.ID)
	var answer tunnelTargetsResponse
	hub.agent(http.MethodGet, targets, machine.HeartbeatToken, "", &answer)
	if answer.Tunnel.PublicKey == "" || answer.Tunnel.ServerEndpoint == "" || answer.Tunnel.TunnelIP == "" || answer.Tunnel.Revoked {
		t.Fatalf("tunnel section %+v", answer.Tunnel)
	}
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	go hub.RunNodeSync(ctx)

	body := fmt.Sprintf(`{"name":"game","protocol":"udp","listen_port":%d,"target_host":"192.168.1.5","node_id":%d}`, 40000, machine.Node.ID)
	if status := hub.call(http.MethodPost, "/port-forwards", body, nil); status != http.StatusCreated {
		t.Fatalf("create port: %d", status)
	}
	hub.expect(commands, tunnel.CommandRefresh)
	hub.agent(http.MethodGet, targets, machine.HeartbeatToken, "", &answer)
	if len(answer.PortForwards) != 1 {
		t.Fatalf("ports %+v", answer.PortForwards)
	}

	if status := hub.call(http.MethodPost, "/groups", `{"name":"family"}`, nil); status != http.StatusCreated {
		t.Fatalf("create group: %d", status)
	}
	select {
	case command := <-commands:
		t.Fatalf("the node was bothered with %q for nothing", command)
	case <-time.After(300 * time.Millisecond):
	}

	endpoint := fmt.Sprintf(`{"server_endpoint":"localhost:%d"}`, hub.port)
	if status := hub.call(http.MethodPatch, "/tunnel/settings", endpoint, nil); status != http.StatusOK {
		t.Fatalf("change address: %d", status)
	}
	hub.expect(commands, tunnel.CommandRefresh)
}

func TestDeletingANodeTellsItToStop(t *testing.T) {
	hub := newHub(t).on()
	_, token := hub.installToken(`{"name":"home"}`)
	machine := hub.enroll(token, "")
	commands := hub.connect(machine)
	if status := hub.call(http.MethodDelete, fmt.Sprintf("/nodes/%d", machine.Node.ID), "", nil); status != http.StatusNoContent {
		t.Fatalf("delete: %d", status)
	}
	hub.expect(commands, tunnel.CommandRemoved)
	if len(hub.tunnel.PeerHandshakes()) != 0 {
		t.Fatal("the deleted node can still connect")
	}
}

func TestReinstallTakesThePlaceOfANode(t *testing.T) {
	hub := newHub(t).on()
	_, token := hub.installToken(`{"name":"home"}`)
	old := hub.enroll(token, "")
	hub.connect(old)
	address := hub.node(old.Node.ID).WGTunnelIP

	_, unused := hub.installToken(fmt.Sprintf(`{"node_id":%d}`, old.Node.ID))
	id, token := hub.installToken(fmt.Sprintf(`{"node_id":%d}`, old.Node.ID))
	var failure apiFailure
	if status := hub.agent(http.MethodPost, "/nodes/enroll", "", `{"token":"`+unused+`","name":"machine"}`, &failure); status != http.StatusUnauthorized {
		t.Fatalf("an older command still works: %d", status)
	}
	replacement := hub.enroll(token, "")
	if replacement.Node.ID != old.Node.ID {
		t.Fatalf("got node %d instead of %d", replacement.Node.ID, old.Node.ID)
	}
	if len(hub.tunnel.PeerHandshakes()) != 0 {
		t.Fatal("the old machine kept its tunnel")
	}
	if status := hub.agent(http.MethodPost, fmt.Sprintf("/nodes/%d/heartbeat", old.Node.ID), old.HeartbeatToken, `{}`, nil); status != http.StatusUnauthorized {
		t.Fatalf("the old machine may still report: %d", status)
	}
	hub.connect(replacement)
	node := hub.node(old.Node.ID)
	if node.WGTunnelIP != address || node.EnrollmentTokenID == nil || *node.EnrollmentTokenID != id {
		t.Fatalf("node %+v", node)
	}

	if status := hub.call(http.MethodPost, "/node-enrollment-tokens", `{"node_id":999}`, nil); status != http.StatusNotFound {
		t.Fatalf("command for a missing node: %d", status)
	}
}

func TestAKnownMachineKeepsItsNode(t *testing.T) {
	hub := newHub(t).on()
	_, first := hub.installToken(`{"name":"home"}`)
	machine := hub.enroll(first, "")
	_, second := hub.installToken(`{"name":"several","single_use":false}`)
	if again := hub.enroll(second, machine.HeartbeatToken); again.Node.ID != machine.Node.ID {
		t.Fatalf("the machine became node %d", again.Node.ID)
	}
	if other := hub.enroll(second, "SOMETHINGELSE"); other.Node.ID == machine.Node.ID {
		t.Fatal("a stranger got the node")
	}
}

func TestRevokedNodeNeedsANewCommand(t *testing.T) {
	hub := newHub(t).on()
	_, token := hub.installToken(`{"name":"home"}`)
	machine := hub.enroll(token, "")
	commands := hub.connect(machine)
	if status := hub.call(http.MethodDelete, fmt.Sprintf("/nodes/%d/wg-tunnel", machine.Node.ID), "", nil); status != http.StatusNoContent {
		t.Fatalf("revoke: %d", status)
	}
	hub.expect(commands, tunnel.CommandRefresh)
	if node := hub.node(machine.Node.ID); node.TunnelProblem != domain.TunnelProblemRevoked {
		t.Fatalf("problem %q", node.TunnelProblem)
	}
	keys, _ := tunnel.GenerateKeyPair()
	var failure apiFailure
	bootstrap := fmt.Sprintf("/nodes/%d/wg-bootstrap", machine.Node.ID)
	if status := hub.agent(http.MethodPost, bootstrap, machine.HeartbeatToken, `{"public_key":"`+keys.PublicKey+`"}`, &failure); status != http.StatusForbidden || failure.Error.Code != "tunnel_revoked" {
		t.Fatalf("a revoked node got a tunnel: %d %+v", status, failure)
	}
	_, token = hub.installToken(fmt.Sprintf(`{"node_id":%d}`, machine.Node.ID))
	hub.connect(hub.enroll(token, machine.HeartbeatToken))
	if node := hub.node(machine.Node.ID); node.TunnelStatus != domain.TunnelStatusConnected || node.TunnelProblem != "" {
		t.Fatalf("status %q, problem %q", node.TunnelStatus, node.TunnelProblem)
	}
}

func TestRejectedEnrollmentsAreShownWithTheirReason(t *testing.T) {
	hub := newHub(t).on()
	attempt := func(id uint) string {
		var tokens []domain.NodeEnrollmentToken
		hub.call(http.MethodGet, "/node-enrollment-tokens", "", &tokens)
		for _, token := range tokens {
			if token.ID == id && token.LastAttemptAt != nil && token.LastAttemptName == "machine" {
				return token.LastAttemptError
			}
		}
		return ""
	}
	try := func(token string) int {
		return hub.agent(http.MethodPost, "/nodes/enroll", "", `{"token":"`+token+`","name":"machine"}`, nil)
	}
	id, token := hub.installToken(`{"name":"home"}`)
	hub.enroll(token, "")
	if status := try(token); status != http.StatusUnauthorized || attempt(id) != "used" {
		t.Fatalf("used: %d %q", status, attempt(id))
	}

	id, token = hub.installToken(`{"name":"later"}`)
	stored, _ := hub.enrollmentTokens.GetByID(context.Background(), id)
	past := time.Now().Add(-time.Minute).UTC()
	stored.ExpiresAt = &past
	if err := hub.enrollmentTokens.Update(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	if status := try(token); status != http.StatusUnauthorized || attempt(id) != "expired" {
		t.Fatalf("expired: %d %q", status, attempt(id))
	}

	id, token = hub.installToken(`{"name":"plain"}`)
	hub.cfg.AllowInsecureDevMode, hub.cfg.NodeRequireHTTPS = false, true
	req := httptest.NewRequest(http.MethodPost, "http://portlyn.example.com/api/v1/nodes/enroll", strings.NewReader(`{"token":"`+token+`","name":"machine"}`))
	if status := hub.serve(req, "", nil); status != http.StatusUpgradeRequired {
		t.Fatalf("insecure: %d", status)
	}
	hub.cfg.AllowInsecureDevMode = true
	if attempt(id) != "insecure" {
		t.Fatalf("insecure: %q", attempt(id))
	}
}
