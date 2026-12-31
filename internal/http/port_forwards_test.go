package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/portforward"
)

func portForwardCall(t *testing.T, server *Server, token, method, path, body string, out any) int {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/port-forwards"+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	csrf := mustIssueCSRFToken(t, server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	server.Router().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, path, rec.Body.String(), err)
		}
	}
	return rec.Code
}

func TestPortForwardValidation(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	token := loginAsAdmin(t, server, "ports@example.com", "StrongPass123!")

	cases := []struct {
		name, body string
		status     int
		message    string
	}{
		{"minimal", `{"name":"minecraft","protocol":"tcp","listen_port":25565,"target_host":"192.168.1.5"}`, 201, ""},
		{"overlap", `{"name":"other","protocol":"tcp+udp","listen_port":25560,"port_count":10,"target_host":"192.168.1.5"}`, 409, "minecraft"},
		{"same port, other protocol", `{"name":"query","protocol":"udp","listen_port":25565,"target_host":"192.168.1.5"}`, 201, ""},
		{"proxy http port", `{"name":"web","protocol":"tcp","listen_port":80,"target_host":"192.168.1.5"}`, 400, "used by Portlyn"},
		{"api port in range", `{"name":"web","protocol":"tcp","listen_port":8070,"port_count":20,"target_host":"192.168.1.5"}`, 400, "8080"},
		{"tunnel port", `{"name":"wg","protocol":"udp","listen_port":51820,"target_host":"192.168.1.5"}`, 400, "tunnel"},
		{"metadata address", `{"name":"meta","protocol":"tcp","listen_port":9000,"target_host":"169.254.169.254"}`, 400, "blocked"},
		{"decimal metadata address", `{"name":"meta","protocol":"tcp","listen_port":9000,"target_host":"2852039166"}`, 400, "169.254.169.254"},
		{"url as host", `{"name":"url","protocol":"tcp","listen_port":9000,"target_host":"http://game"}`, 400, "without scheme"},
		{"range past the end", `{"name":"end","protocol":"tcp","listen_port":65530,"port_count":10,"target_host":"192.168.1.5"}`, 400, "65535"},
		{"bad allowlist", `{"name":"acl","protocol":"tcp","listen_port":9000,"target_host":"192.168.1.5","ip_allowlist":["friends"]}`, 400, "friends"},
		{"proxy protocol on udp", `{"name":"pp","protocol":"udp","listen_port":9000,"target_host":"192.168.1.5","proxy_protocol":true}`, 400, "proxy_protocol"},
		{"unknown node", `{"name":"node","protocol":"udp","listen_port":9000,"target_host":"192.168.1.5","node_id":99}`, 400, "node does not exist"},
		{"own api as target", `{"name":"api","protocol":"tcp","listen_port":9000,"target_host":"localhost","target_port":8080}`, 400, "own ports"},
		{"bad protocol", `{"name":"sctp","protocol":"sctp","listen_port":9000,"target_host":"192.168.1.5"}`, 400, "protocol"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var body json.RawMessage
			if status := portForwardCall(t, server, token, http.MethodPost, "", tc.body, &body); status != tc.status {
				t.Fatalf("got %d, want %d: %s", status, tc.status, body)
			}
			if !strings.Contains(string(body), tc.message) {
				t.Fatalf("%s does not mention %q", body, tc.message)
			}
		})
	}
}

func TestPortForwardLifecycleWithNode(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	token := loginAsAdmin(t, server, "ports@example.com", "StrongPass123!")
	node := &domain.Node{
		Name:               "home",
		Status:             domain.NodeStatusOnline,
		HeartbeatAuthMode:  "token",
		HeartbeatTokenHash: hashOpaqueToken("NODETOKEN"),
		WGPublicKey:        "nodepub",
		WGTunnelIP:         "10.42.0.2",
	}
	if err := server.nodes.Create(ctx, node); err != nil {
		t.Fatal(err)
	}

	type response struct {
		ID         uint   `json:"id"`
		NodeName   string `json:"node_name"`
		TargetPort int    `json:"target_port"`
		Enabled    bool   `json:"enabled"`
		Status     struct {
			State string `json:"state"`
			Error string `json:"error"`
		} `json:"status"`
	}
	var created response
	body := fmt.Sprintf(`{"name":"valheim","protocol":"udp","listen_port":2456,"port_count":2,"target_host":"192.168.1.9","node_id":%d}`, node.ID)
	if status := portForwardCall(t, server, token, http.MethodPost, "", body, &created); status != http.StatusCreated {
		t.Fatalf("create: %d %+v", status, created)
	}
	if created.NodeName != "home" || created.TargetPort != 2456 || !created.Enabled {
		t.Fatalf("unexpected forward %+v", created)
	}
	path := fmt.Sprintf("/%d", created.ID)

	poll := func(query string) []tunnelPortForwardItem {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d/tunnel-targets%s", node.ID, query), nil)
		req.Header.Set("Authorization", "Bearer NODETOKEN")
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		var out struct {
			PortForwards []tunnelPortForwardItem `json:"port_forwards"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("poll: %d %s", rec.Code, rec.Body.String())
		}
		return out.PortForwards
	}
	state := func() string {
		t.Helper()
		var got response
		if status := portForwardCall(t, server, token, http.MethodGet, path, "", &got); status != http.StatusOK {
			t.Fatalf("get: %d", status)
		}
		return strings.TrimSpace(got.Status.State + " " + got.Status.Error)
	}

	poll("")
	if got := state(); got != "error node agent is too old, update it" {
		t.Fatalf("old agent: %q", got)
	}
	sent := poll("?port_forwards=1")
	if len(sent) != 2 || sent[0].LocalAddr != "192.168.1.9:2456" || sent[1].LocalAddr != "192.168.1.9:2457" || sent[1].ListenPort != sent[0].ListenPort+1 {
		t.Fatalf("node got %+v", sent)
	}
	if got := state(); strings.HasPrefix(got, "pending") || strings.HasPrefix(got, "error") {
		t.Fatalf("after poll: %q", got)
	}

	if status := portForwardCall(t, server, token, http.MethodPatch, path, `{"target_host":"192.168.1.10"}`, nil); status != http.StatusOK {
		t.Fatalf("update: %d", status)
	}
	if got := state(); got != "pending" {
		t.Fatalf("after target change: %q", got)
	}
	if moved := poll("?port_forwards=1"); moved[0].ListenPort == sent[0].ListenPort || moved[0].LocalAddr != "192.168.1.10:2456" {
		t.Fatalf("node got %+v after %+v", moved, sent)
	}

	if status := portForwardCall(t, server, token, http.MethodPatch, path, `{"enabled":false}`, nil); status != http.StatusOK {
		t.Fatalf("disable: %d", status)
	}
	if got := poll("?port_forwards=1"); len(got) != 0 {
		t.Fatalf("disabled forward was sent to the node: %+v", got)
	}
	if status := portForwardCall(t, server, token, http.MethodDelete, path, "", nil); status != http.StatusNoContent {
		t.Fatalf("delete: %d", status)
	}
	if status := portForwardCall(t, server, token, http.MethodGet, path, "", nil); status != http.StatusNotFound {
		t.Fatalf("get after delete: %d", status)
	}
}

func TestOldAgentIsNamedAfterAFailedVisit(t *testing.T) {
	failed := portforward.Status{State: portforward.StateError, Error: "target is not reachable", Total: 3}
	got := nodePoll{}.explain(failed, 20001)
	if got.Error != "node agent is too old, update it" || got.Total != 3 {
		t.Fatalf("old agent: %+v", got)
	}
	if got := (nodePoll{supports: true}).explain(failed, 20001); got.Error != failed.Error {
		t.Fatalf("current agent: %+v", got)
	}
}
