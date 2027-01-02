package http

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/webterm"
)

func sshGreeter(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, "SSH-2.0-box\r\n")
			_ = conn.Close()
		}
	}()
	return listener.Addr().String()
}

func TestSSHServicesHaveTargetsToo(t *testing.T) {
	f := newTargetsFixture(t)
	f.proxy.SetTerminals(webterm.New(webterm.Options{Store: store.NewTerminalStore(f.db), Dial: f.proxy.TerminalDialer(false)}))
	box := func(rest string) string {
		return fmt.Sprintf(`{"name":"box","domain_id":%d,"path":"/","tls_mode":"offload","access_policy":{"access_mode":"authenticated"},"auth_policy":"authenticated",%s}`, f.site.ID, rest)
	}
	f.call(http.MethodPost, "/api/v1/services", box(`"targets":[{"url":"ssh://127.0.0.1:1"},{"url":"http://127.0.0.1:2"}]`), 400)
	f.call(http.MethodPost, "/api/v1/services", box(`"targets":[{"url":"ssh://127.0.0.1:1"},{"url":"ssh://127.0.0.1:2"}],"spread_targets":true`), 400)
	f.call(http.MethodPost, "/api/v1/services", box(`"target_url":"ssh://127.0.0.1:1","delivery":{"redirect":{}}`), 400)

	answers := sshGreeter(t)
	created := f.call(http.MethodPost, "/api/v1/services", box(fmt.Sprintf(`"targets":[{"url":"ssh://127.0.0.1:1"},{"url":"ssh://%s"}]`, answers)), 201)
	if created.Status != "healthy" || created.Targets[0].Status != "unhealthy" || created.Targets[1].Status != "healthy" {
		t.Fatalf("%+v", created)
	}
	path := fmt.Sprintf("/api/v1/services/%d", created.ID)
	f.call(http.MethodPatch, path, fmt.Sprintf(`{"targets":[{"url":"ssh://127.0.0.1","node_id":%d},{"url":"ssh://%s"}]}`, f.node.ID, answers), 200)
	services, err := f.services.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	node, err := f.tunnelTargets(t.Context(), f.node)
	if err != nil || len(node.Targets) != 1 || node.Targets[0].LocalAddr != "127.0.0.1:22" || node.Targets[0].ListenPort != services[0].AllTargets()[0].Port() {
		t.Fatalf("the node does not lead to the shell: %+v %v", node.Targets, err)
	}

	if closed := f.call(http.MethodPatch, path, `{"delivery":{"maintenance":{"on":true}}}`, 200); closed.Status != "maintenance" {
		t.Fatalf("%+v", closed)
	}
	req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	req.RemoteAddr = "203.0.113.7:4711"
	rec := httptest.NewRecorder()
	f.ProxyHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "maintenance") {
		t.Fatalf("maintenance: %d %s", rec.Code, rec.Body)
	}
}

func TestVNCIsNotAskedWhetherItRuns(t *testing.T) {
	f := newTargetsFixture(t)
	f.proxy.SetTerminals(webterm.New(webterm.Options{Store: store.NewTerminalStore(f.db), Dial: f.proxy.TerminalDialer(false)}))
	item := f.service([]domain.ServiceTarget{{URL: "vnc://127.0.0.1:1", MAC: "00:11:22:33:44:55"}, {URL: "vnc://127.0.0.1:2"}}, nil)
	if checks, err := f.monitorChecks(t.Context()); err != nil || len(checks) != 0 {
		t.Fatalf("%+v %v", checks, err)
	}
	if info := f.evaluateServiceHealth(t.Context(), item); info.Reason != healthNotChecked {
		t.Fatalf("%+v", info)
	}
	if problems := f.evaluateServiceStatus(t.Context()); len(problems) != 0 {
		t.Fatalf("a desktop counts as a problem: %+v", problems)
	}
}

func TestAGroupDoesNotOpenATerminal(t *testing.T) {
	f := newTargetsFixture(t)
	item := domain.Service{TargetURL: "ssh://192.168.1.20", UseGroupPolicy: true, ServiceGroups: []domain.ServiceGroup{{ID: 1, Name: "Open", DefaultAccessPolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic}, AccessMethod: domain.AccessMethodPIN}}}
	e := &explanation{}
	f.explainWaysIn(t.Context(), e, &item, explainRequest{}, visitNow{at: time.Now()})
	if e.decision != "deny_unauthenticated" {
		t.Fatalf("%q %+v", e.decision, e.steps)
	}
}
