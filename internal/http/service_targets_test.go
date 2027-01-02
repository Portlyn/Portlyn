package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/monitor"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
	"portlyn/internal/wake"
)

type targetsFixture struct {
	*Server
	t     *testing.T
	token string
	site  *domain.Domain
	node  *domain.Node
}

type serviceAnswer struct {
	ID            uint                    `json:"id"`
	TargetURL     string                  `json:"target_url"`
	NodeID        *uint                   `json:"node_id"`
	Targets       []serviceTargetResponse `json:"targets"`
	SpreadTargets bool                    `json:"spread_targets"`
	HealthPath    string                  `json:"health_path"`
	Status        string                  `json:"service_status"`
}

func newTargetsFixture(t *testing.T) *targetsFixture {
	t.Helper()
	server, cleanup := newIntegrationServer(t)
	t.Cleanup(cleanup)
	server.proxy = proxy.NewManager(store.NewRoutingStore(server.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(), nil, nil, nil, nil, proxy.ManagerOptions{ServiceDeploymentStore: server.services})
	server.monitoring = store.NewMonitorStore(server.db)
	f := &targetsFixture{Server: server, t: t, token: loginAsAdmin(t, server, "admin@example.com", "StrongPass123!"), site: &domain.Domain{Name: "example.com", Type: "root"}}
	f.node = &domain.Node{Name: "nas", Status: domain.NodeStatusOnline, HeartbeatAuthMode: "token", HeartbeatTokenHash: hashOpaqueToken("NODETOKEN"), WGTunnelIP: "10.42.0.2"}
	if err := errors.Join(server.domains.Create(t.Context(), f.site), server.nodes.Create(t.Context(), f.node)); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *targetsFixture) call(method, path, body string, want int) serviceAnswer {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	csrf := mustIssueCSRFToken(f.t, f.Server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	f.Router().ServeHTTP(rec, req)
	if rec.Code != want {
		f.t.Fatalf("%s %s %s: got %d %s, want %d", method, path, body, rec.Code, rec.Body.String(), want)
	}
	var answer serviceAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &answer)
	return answer
}

func (f *targetsFixture) body(rest string) string {
	return fmt.Sprintf(`{"name":"photos","domain_id":%d,"path":"/","tls_mode":"offload","access_policy":{"access_mode":"public"},%s}`, f.site.ID, rest)
}

func TestSeveralTargetsThroughTheAPI(t *testing.T) {
	f := newTargetsFixture(t)
	created := f.call(http.MethodPost, "/api/v1/services", f.body(`"target_url":"http://127.0.0.1:1"`), 201)
	if len(created.Targets) != 1 || created.Targets[0].ID != 0 || created.Targets[0].Status == "pending" {
		t.Fatalf("a simple service: %+v", created)
	}
	path := fmt.Sprintf("/api/v1/services/%d", created.ID)
	port := func(url string) (found int) {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/nodes/%d/tunnel-targets", f.node.ID), nil)
		req.Header.Set("Authorization", "Bearer NODETOKEN")
		rec := httptest.NewRecorder()
		f.Router().ServeHTTP(rec, req)
		var body tunnelTargetsResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		for _, item := range body.Targets {
			if item.LocalAddr == url {
				found = item.ListenPort
			}
		}
		return found
	}
	moved := f.call(http.MethodPatch, path, fmt.Sprintf(`{"node_id":%d}`, f.node.ID), 200)
	if moved.NodeID == nil || port("127.0.0.1:1") != domain.ServiceTunnelPort(created.ID) {
		t.Fatalf("%+v", moved)
	}

	two := f.call(http.MethodPatch, path, fmt.Sprintf(`{"targets":[{"url":"http://127.0.0.1:1","node_id":%d},{"url":"http://127.0.0.1:2","node_id":%d,"mac":"00-11-22-AA-BB-CC"}],"spread_targets":true,"health_path":"/health?full=1"}`, f.node.ID, f.node.ID), 200)
	if len(two.Targets) != 2 || two.Targets[1].MAC != "00:11:22:aa:bb:cc" || !two.SpreadTargets || two.HealthPath != "/health?full=1" {
		t.Fatalf("%+v", two)
	}
	firstPort, secondPort := port("127.0.0.1:1"), port("127.0.0.1:2")
	if firstPort != domain.ServiceTunnelPort(created.ID) || secondPort == 0 {
		t.Fatalf("the node has to listen anew: %d %d", firstPort, secondPort)
	}

	turned := f.call(http.MethodPatch, path, fmt.Sprintf(`{"targets":[{"id":%d,"url":"http://127.0.0.1:2","node_id":%d,"mac":"00:11:22:aa:bb:cc"},{"url":"http://127.0.0.1:1","node_id":%d}]}`, two.Targets[1].ID, f.node.ID, f.node.ID), 200)
	if turned.TargetURL != "http://127.0.0.1:2" || turned.Targets[0].ID != two.Targets[1].ID || port("127.0.0.1:1") != firstPort || port("127.0.0.1:2") != secondPort {
		t.Fatalf("%+v", turned)
	}
	f.call(http.MethodDelete, fmt.Sprintf("/api/v1/nodes/%d", f.node.ID), "", 409)

	old := f.call(http.MethodPatch, path, `{"target_url":"http://127.0.0.9:3","clear_node_id":true}`, 200)
	if old.TargetURL != "http://127.0.0.9:3" || old.Targets[0].URL != old.TargetURL || old.Targets[0].NodeID != nil || old.Targets[0].MAC != "" || len(old.Targets) != 2 {
		t.Fatalf("clients that only know target_url: %+v", old)
	}
	if kept := f.call(http.MethodPatch, path, `{"name":"pictures"}`, 200); len(kept.Targets) != 2 || kept.HealthPath == "" {
		t.Fatalf("%+v", kept)
	}
	single := f.call(http.MethodPatch, path, fmt.Sprintf(`{"targets":[{"url":"http://127.0.0.1:1","node_id":%d}]}`, f.node.ID), 200)
	if single.Targets[0].ID != 0 || port("127.0.0.1:1") != firstPort {
		t.Fatalf("%+v", single)
	}

	for name, body := range map[string]string{
		"none":          `{"targets":[]}`,
		"twice":         `{"targets":[{"url":"http://127.0.0.1:1"},{"url":"http://127.0.0.1:1"}]}`,
		"cloud address": `{"targets":[{"url":"http://127.0.0.1:1"},{"url":"http://169.254.169.254"}]}`,
		"no such node":  `{"targets":[{"url":"http://127.0.0.1:1","node_id":99}]}`,
		"broadcast":     `{"targets":[{"url":"http://127.0.0.1:1","mac":"ff:ff:ff:ff:ff:ff"}]}`,
		"other host":    `{"health_path":"//evil.example/"}`,
		"no path":       `{"health_path":"health"}`,
		"line break":    `{"health_path":"/a\r\nHost: b"}`,
		"status":        `{"health_status":99}`,
		"too often":     `{"health_interval":5}`,
	} {
		t.Run(name, func(t *testing.T) { f.call(http.MethodPatch, path, body, 400) })
	}

	put := f.call(http.MethodPut, "/api/v1/services", f.body(`"targets":[{"url":"http://127.0.0.1:1"},{"url":"http://127.0.0.1:2"}]`), 200)
	if put.ID != created.ID || put.TargetURL != "http://127.0.0.1:1" || len(put.Targets) != 2 || put.HealthPath != "" {
		t.Fatalf("%+v", put)
	}
	f.call(http.MethodPost, "/api/v1/services", f.body(`"subdomain":"x"`), 400)
}

func (f *targetsFixture) service(targets []domain.ServiceTarget, change func(*domain.Service)) domain.Service {
	f.t.Helper()
	long := time.Now().UTC().Add(-time.Hour)
	item := &domain.Service{Name: "photos", DomainID: f.site.ID, Path: "/", TargetURL: targets[0].URL, TLSMode: "offload", Enabled: true, LastDeployedAt: &long, Targets: targets}
	if change != nil {
		change(item)
	}
	if err := f.services.Create(f.t.Context(), item); err != nil {
		f.t.Fatal(err)
	}
	return *item
}

func TestOneTargetThatAnswersIsEnough(t *testing.T) {
	f := newTargetsFixture(t)
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	item := f.service([]domain.ServiceTarget{{URL: "http://127.0.0.1:1"}, {URL: up.URL}}, nil)

	var told []string
	round := monitor.New(monitor.Options{Store: f.monitoring, Checks: f.monitorChecks, Tell: func(_ context.Context, events []monitor.Event) {
		for _, event := range events {
			_, message := alert(event, 0)
			told = append(told, message)
		}
	}})
	for range 2 {
		if err := round.Round(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || told[0] != "127.0.0.1:1 does not answer. photos runs on another target." {
		t.Fatalf("%q", told)
	}
	info := f.lastServicesHealth(t.Context(), []domain.Service{item})[item.ID]
	if info.Status != "healthy" || info.Targets[item.Targets[0].ID].Status != "unhealthy" || info.Targets[item.Targets[1].ID].Status != "healthy" {
		t.Fatalf("%+v", info)
	}
	states, err := f.monitoring.TargetStates(t.Context())
	if err != nil || len(states) != 2 {
		t.Fatalf("%+v %v", states, err)
	}

	up.Close()
	told = nil
	for range 2 {
		if err := round.Round(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if len(told) != 1 || !strings.HasPrefix(told[0], "photos does not answer.") {
		t.Fatalf("%q", told)
	}
}

func TestASleepingMachineIsNoOutage(t *testing.T) {
	f := newTargetsFixture(t)
	f.service([]domain.ServiceTarget{{URL: "http://192.0.2.1", MAC: "00:11:22:33:44:55"}}, nil)
	checks, err := f.monitorChecks(t.Context())
	if err != nil || len(checks) != 2 {
		t.Fatalf("%+v %v", checks, err)
	}
	for _, check := range checks {
		if check.OK || !check.Settling || check.Reason != healthAsleep {
			t.Fatalf("%+v", check)
		}
	}
}

func TestAMachineThatRefusesIsAwake(t *testing.T) {
	f := newTargetsFixture(t)
	item := f.service([]domain.ServiceTarget{{URL: "http://127.0.0.1:1", MAC: "00:11:22:33:44:55"}}, nil)
	if info := f.evaluateServiceHealth(t.Context(), item); info.Status != "unhealthy" {
		t.Fatalf("%+v", info)
	}
	woken := time.Now().Add(-time.Minute)
	item.Targets[0].WokenAt = &woken
	if info := f.evaluateServiceHealth(t.Context(), item); info.Status != healthAsleep {
		t.Fatalf("the app is still starting: %+v", info)
	}
}

func TestServicesDecideHowTheyAreChecked(t *testing.T) {
	f := newTargetsFixture(t)
	var asked atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path == "/status" && r.URL.RawQuery == "deep=1" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	item := f.service([]domain.ServiceTarget{{URL: target.URL + "/app"}, {URL: "http://192.0.2.1", MAC: "00:11:22:33:44:55"}}, func(item *domain.Service) {
		item.HealthPath, item.HealthStatus, item.HealthInterval = "/status?deep=1", 204, 300
	})
	round := monitor.New(monitor.Options{Store: f.monitoring, Checks: f.monitorChecks})
	for range 3 {
		if err := round.Round(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	info := f.lastServicesHealth(t.Context(), []domain.Service{item})[item.ID]
	if info.Status != "healthy" || len(info.Targets) != 2 || asked.Load() != 1 {
		t.Fatalf("%+v, asked %d times", info, asked.Load())
	}
	item.HealthStatus, item.Targets = 200, item.Targets[:1]
	if info := f.evaluateServiceHealth(t.Context(), item); info.Status != "unhealthy" || info.Error != "returned status 204" {
		t.Fatalf("%+v", info)
	}
	item.Targets = item.Targets[:2]
	now := time.Now()
	woken := now.Add(-time.Minute)
	recent, late := now.Add(-30*time.Second), now.Add(-290*time.Second)
	for name, test := range map[string]struct {
		service, target domain.MonitorState
		woken           *time.Time
		due             bool
	}{
		"interval is over": {service: domain.MonitorState{OK: true, CheckedAt: late}, target: domain.MonitorState{OK: true}, due: true},
		"all fine":         {service: domain.MonitorState{OK: true, CheckedAt: recent}, target: domain.MonitorState{OK: true}},
		"service failed":   {service: domain.MonitorState{Reason: "target_probe_failed", CheckedAt: recent}, target: domain.MonitorState{OK: true}, due: true},
		"one failed":       {service: domain.MonitorState{OK: true, CheckedAt: recent}, target: domain.MonitorState{Reason: "target_probe_failed"}, due: true},
		"one asleep":       {service: domain.MonitorState{OK: true, CheckedAt: recent}, target: domain.MonitorState{Reason: healthAsleep}},
		"one just woken":   {service: domain.MonitorState{OK: true, CheckedAt: recent}, target: domain.MonitorState{Reason: healthAsleep}, woken: &woken, due: true},
	} {
		item.Targets[1].WokenAt = test.woken
		known := map[stateKey]domain.MonitorState{
			{domain.MonitorKindService, item.ID}:           test.service,
			{domain.MonitorKindTarget, item.Targets[1].ID}: test.target,
		}
		if due := checkIsDue(item, known, now); due != test.due {
			t.Errorf("%s: due is %v", name, due)
		}
	}
}

func TestWakingThroughTheAPI(t *testing.T) {
	f := newTargetsFixture(t)
	item := f.service([]domain.ServiceTarget{{URL: "http://192.0.2.1", MAC: "00:11:22:33:44:55"}, {URL: "http://192.0.2.2"}}, nil)
	var orders []wake.Order
	f.wakeSender = func(_ context.Context, order wake.Order) (wake.Answer, error) {
		orders = append(orders, order)
		if len(orders) == 1 {
			return wake.Answer{}, wake.ErrNoNetwork
		}
		return wake.Answer{MAC: order.MAC, SameNetwork: len(orders) > 2}, nil
	}
	path := func(id uint) string { return fmt.Sprintf("/api/v1/services/%d/targets/%d/wake", item.ID, id) }
	woken := func() *time.Time {
		state, err := f.services.GetByID(t.Context(), item.ID)
		if err != nil {
			t.Fatal(err)
		}
		return targetsResponse(*state, serviceHealthInfo{})[0].WokenAt
	}
	f.call(http.MethodPost, path(item.Targets[0].ID), "", 502)
	f.call(http.MethodPost, path(item.Targets[0].ID), "", 200)
	if woken() != nil {
		t.Fatal("a packet in another network wakes nobody")
	}
	f.call(http.MethodPost, path(item.Targets[0].ID), "", 429)
	if err := f.db.Exec("UPDATE service_targets SET woken_at = ?", time.Now().UTC().Add(-time.Hour)).Error; err != nil {
		t.Fatal(err)
	}
	f.call(http.MethodPost, path(item.Targets[0].ID), "", 200)
	if woken() == nil {
		t.Fatal("the machine is waking up")
	}
	f.call(http.MethodPost, path(item.Targets[0].ID), "", 429)
	f.call(http.MethodPost, path(item.Targets[1].ID), "", 409)
	f.call(http.MethodPost, path(999), "", 404)
	if len(orders) != 3 || orders[1] != (wake.Order{MAC: "00:11:22:33:44:55", Host: "192.0.2.1"}) {
		t.Fatalf("%+v", orders)
	}
	if err := f.wakeForVisitor(t.Context(), item, item.Targets[0]); err != nil || len(orders) != 3 {
		t.Fatalf("%v, %d packets", err, len(orders))
	}
	f.call(http.MethodGet, "/api/v1/mac-address?host=169.254.169.254", "", 400)
	f.call(http.MethodGet, fmt.Sprintf("/api/v1/mac-address?host=192.168.1.20&node_id=%d", f.node.ID), "", 502)
}

func TestOldNodesAreNamedAsTooOld(t *testing.T) {
	dial := func(err error) func(context.Context, string, string) (net.Conn, error) {
		return func(context.Context, string, string) (net.Conn, error) { return nil, err }
	}
	node := domain.Node{WGTunnelIP: "10.42.0.2"}
	refused := &net.OpError{Op: "connect", Err: errors.New("connection was refused")}
	if _, err := askNodeOver(t.Context(), dial(refused), node, "/wake", wake.Order{}); !errors.Is(err, errNodeTooOld) {
		t.Fatal(err)
	}
	if _, err := askNodeOver(t.Context(), dial(context.DeadlineExceeded), node, "/wake", wake.Order{}); !errors.Is(err, errNodeAway) {
		t.Fatal(err)
	}
}
