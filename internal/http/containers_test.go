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
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

type containerHub struct {
	*Server
	t     *testing.T
	node  *domain.Node
	site  *domain.Domain
	token string
}

func newContainerHub(t *testing.T) *containerHub {
	t.Helper()
	server, cleanup := newIntegrationServer(t)
	t.Cleanup(cleanup)
	server.proxy = proxy.NewManager(store.NewRoutingStore(server.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(), nil, nil, nil, nil, proxy.ManagerOptions{ServiceDeploymentStore: server.services})
	node := &domain.Node{Name: "nas", HeartbeatAuthMode: "token", HeartbeatTokenHash: hashOpaqueToken("NODETOKEN"), WGTunnelIP: "10.42.0.2"}
	if err := server.nodes.Create(t.Context(), node); err != nil {
		t.Fatal(err)
	}
	site := &domain.Domain{Name: "example.com", Type: "root"}
	if err := server.domains.Create(t.Context(), site); err != nil {
		t.Fatal(err)
	}
	return &containerHub{Server: server, t: t, node: node, site: site}
}

// report tells whether the nodes hear about new targets.
func (h *containerHub) report(containers ...domain.Container) bool {
	h.t.Helper()
	body, _ := json.Marshal(domain.ContainerReport{Containers: containers})
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/nodes/%d/containers", h.node.ID), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer NODETOKEN")
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		h.t.Fatalf("report: %d %s", rec.Code, rec.Body)
	}
	select {
	case <-h.nodeChanges.trigger:
		return true
	default:
		return false
	}
}

func (h *containerHub) call(handler http.HandlerFunc, body string) (int, string) {
	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

func (h *containerHub) patch(path, body string) int {
	h.t.Helper()
	if h.token == "" {
		h.token = loginAsAdmin(h.t, h.Server, "admin@example.com", "StrongPass123!")
	}
	req := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+h.token)
	csrf := mustIssueCSRFToken(h.t, h.Server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	return rec.Code
}

func (h *containerHub) allow(allowed bool) {
	h.t.Helper()
	if code, body := h.call(h.handleAllowContainerLabels, fmt.Sprintf(`{"node_id":%d,"allowed":%v}`, h.node.ID, allowed)); code != http.StatusOK {
		h.t.Fatalf("allow: %d %s", code, body)
	}
}

func (h *containerHub) all() []domain.Service {
	h.t.Helper()
	items, err := h.services.List(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return items
}

func (h *containerHub) list() containersResponse {
	h.t.Helper()
	out, err := h.listContainers(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return out
}

func (h *containerHub) goneSince(ago time.Duration) {
	h.t.Helper()
	if err := h.db.Model(&domain.ServiceContainer{}).Where("1 = 1").Update("seen_at", time.Now().UTC().Add(-ago)).Error; err != nil {
		h.t.Fatal(err)
	}
}

func labelled(name, address string, labels ...string) domain.Container {
	out := domain.Container{Name: name, Image: "traefik/whoami", Labels: map[string]string{"enable": "true"}, Ports: []domain.ContainerPort{tcpPort(address, 80, 80)}}
	for i := 0; i+1 < len(labels); i += 2 {
		out.Labels[labels[i]] = labels[i+1]
	}
	return out
}

func TestLabelsDoNothingUntilAnAdminAllowsThem(t *testing.T) {
	h := newContainerHub(t)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com", "access", "public"))
	if services := h.all(); len(services) != 0 {
		t.Fatalf("published without permission: %+v", services)
	}
	if list := h.list(); len(list.Containers) != 1 || !list.Containers[0].WantsService || list.Servers[0].LabelsAllowed {
		t.Fatalf("got %+v", list)
	}
	h.allow(true)
	services := h.all()
	if len(services) != 1 || services[0].AccessMode != domain.AccessModePublic || *services[0].NodeID != h.node.ID || services[0].Subdomain != "who" || services[0].LastDeployedAt == nil {
		t.Fatalf("got %+v", services)
	}
	allowed := labelled("whoami", "172.17.0.2", "host", "who.example.com", "access", "public")
	if !h.report(allowed) || h.report(allowed) {
		t.Fatal("the node has to hear about its new target once")
	}
	h.allow(false)
	if services := h.all(); services[0].Enabled {
		t.Fatal("still published after the permission was taken back")
	}
	h.allow(true)
	if services := h.all(); !services[0].Enabled {
		t.Fatal("did not come back")
	}
}

func TestLabelServicesFollowTheirContainer(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com"))
	service := h.all()[0]
	if service.AccessMode != domain.AccessModeAuthenticated || service.AuthPolicy != domain.AuthPolicyAuthenticated || service.Name != "whoami" {
		t.Fatalf("the default must ask for an account: %+v", service)
	}
	if h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com")) {
		t.Fatal("nothing changed")
	}
	if !h.report(labelled("whoami", "172.17.0.9", "host", "new.example.com", "access", "public", "name", "Who")) {
		t.Fatal("the node has to fetch the new target")
	}
	service = h.all()[0]
	if service.TargetURL != "http://172.17.0.9:80" || service.Subdomain != "new" || service.AccessMode != domain.AccessModePublic || service.Name != "Who" {
		t.Fatalf("got %+v", service)
	}
	h.report(labelled("whoami", "172.17.0.9", "host", "new.example.com"))
	if service = h.all()[0]; service.AccessMode != domain.AccessModeAuthenticated || service.Name != "whoami" {
		t.Fatalf("without the labels the defaults apply again: %+v", service)
	}

	h.report()
	if !h.all()[0].Enabled {
		t.Fatal("paused right away")
	}
	h.goneSince(11 * time.Minute)
	h.report()
	if h.all()[0].Enabled || h.list().Services[0].Problem != problemGone {
		t.Fatalf("not paused: %+v", h.list().Services)
	}
	h.report(labelled("whoami", "172.17.0.9", "host", "new.example.com"))
	if !h.all()[0].Enabled || h.list().Services[0].Problem != "" {
		t.Fatalf("did not come back: %+v", h.list().Services)
	}

	h.goneSince(11 * time.Minute)
	h.report(labelled("renamed", "172.17.0.3", "host", "new.example.com"))
	if services := h.all(); len(services) != 1 || !services[0].Enabled || h.list().Services[0].Container != "renamed" {
		t.Fatalf("a renamed container must keep its service: %+v", h.list())
	}
	h.report(domain.Container{Name: "renamed", Ports: []domain.ContainerPort{tcpPort("172.17.0.3", 80, 80)}})
	if h.all()[0].Enabled {
		t.Fatal("still published without its label")
	}
}

func TestAPauseByHandStays(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com"))
	service := h.all()[0]
	service.Enabled = false
	if err := h.services.Update(t.Context(), &service); err != nil {
		t.Fatal(err)
	}
	h.goneSince(11 * time.Minute)
	h.report()
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com"))
	if h.all()[0].Enabled {
		t.Fatal("a service somebody paused was turned on again")
	}
}

func TestAPauseThroughTheAPIStaysWhenTheContainerComesBack(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	who := labelled("whoami", "172.17.0.2", "host", "who.example.com")
	h.report(who)
	h.goneSince(11 * time.Minute)
	h.report()
	if code := h.patch(fmt.Sprintf("/api/v1/services/%d", h.all()[0].ID), `{"enabled":false}`); code != http.StatusOK {
		t.Fatal(code)
	}
	h.report(who)
	if h.all()[0].Enabled {
		t.Fatal("the container ended a pause that somebody wanted")
	}
}

func TestContainersMayExchangeTheirHosts(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	const a, b, c = "a.example.com", "b.example.com", "c.example.com"
	report := func(aa, bb, cc string) {
		h.report(labelled("aa", "172.17.0.2", "host", aa), labelled("bb", "172.17.0.3", "host", bb), labelled("cc", "172.17.0.4", "host", cc))
	}
	check := func(step, aa, bb, cc string) {
		t.Helper()
		for i, want := range []string{aa, bb, cc} {
			service := h.all()[i]
			host := ""
			if service.Enabled {
				host = service.Subdomain + ".example.com"
			}
			if host != want {
				t.Errorf("%s: %s has %q, want %q", step, service.Name, host, want)
			}
		}
	}
	report(a, b, c)
	check("first", a, b, c)
	report(b, a, c)
	check("two swap", b, a, c)
	report(a, c, b)
	check("all in a circle", a, c, b)

	own := &domain.Service{Name: "Mine", DomainID: h.site.ID, Subdomain: "mine", Path: "/", TargetURL: "http://10.0.0.1", TLSMode: "offload", Enabled: true}
	if err := h.services.Create(t.Context(), own); err != nil {
		t.Fatal(err)
	}
	report(c, "mine.example.com", a)
	check("whoever cannot move keeps the others waiting", "", "", "")
	report(c, b, a)
	check("solved", c, b, a)
	report(b, a, a)
	check("two want what the third keeps", "", "", a)
}

func TestABadLabelOnlyAffectsItsContainer(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("aa", "172.17.0.2", "host", "a.example.com", "access", "public"), labelled("bb", "172.17.0.3", "host", "b.example.com"))
	h.report(labelled("aa", "172.17.0.2", "host", "a.example.com", "access", "accout"), labelled("bb", "172.17.0.4", "host", "b.example.com"))
	services := h.all()
	if services[0].Enabled {
		t.Error("a public service must close when its access label is not understood")
	}
	if !services[1].Enabled || services[1].TargetURL != "http://172.17.0.4:80" {
		t.Errorf("the other container was held up: %+v", services[1])
	}
	list := h.list()
	if !strings.Contains(list.Containers[0].Problem, "portlyn.access") || list.Containers[1].Problem != "" || !strings.Contains(list.Services[0].Problem, "portlyn.access") {
		t.Errorf("the reason is not shown: %+v", list)
	}
}

func TestLabelsNeverTakeOverAServiceMadeByHand(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	own := &domain.Service{Name: "Mine", DomainID: h.site.ID, Subdomain: "who", Path: "/app", TargetURL: "http://10.0.0.1", TLSMode: "offload", Enabled: true, AccessMode: domain.AccessModeRestricted}
	if err := h.services.Create(t.Context(), own); err != nil {
		t.Fatal(err)
	}
	h.report(labelled("aa", "172.17.0.2", "host", "who.example.com", "access", "public"), labelled("bb", "172.17.0.3", "host", "b.example.com"), labelled("cc", "172.17.0.4", "host", "b.example.com"))
	services := h.all()
	if len(services) != 2 || services[0].TargetURL != "http://10.0.0.1" || services[0].AccessMode != domain.AccessModeRestricted || services[1].TargetURL != "http://172.17.0.3:80" {
		t.Fatalf("got %+v", services)
	}
	list := h.list()
	if !strings.Contains(list.Containers[0].Problem, "used by the service Mine") || !strings.Contains(list.Containers[2].Problem, "used by the service bb") {
		t.Fatalf("got %+v", list.Containers)
	}
}

func TestLabelServicesAreReadOnlyWhereTheLabelDecides(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com", "access", "account"))
	service := h.all()[0]
	path := fmt.Sprintf("/api/v1/services/%d", service.ID)
	for _, body := range []string{
		`{"target_url":"http://10.0.0.1"}`,
		`{"clear_node_id":true}`,
		`{"subdomain":"other"}`,
		`{"access_policy":{"access_mode":"public"}}`,
		`{"auth_policy":"public"}`,
		`{"targets":[{"url":"http://10.0.0.1"},{"url":"http://172.17.0.2:80"}]}`,
		`{"target_url":"https://new.example.net","delivery":{"redirect":{}}}`,
		`{"delivery":{"redirect":{}}}`,
	} {
		if code := h.patch(path, body); code != http.StatusConflict {
			t.Errorf("a label can be overruled by hand: %s got %d", body, code)
		}
	}
	if code := h.patch(path, `{"name":"Other","subdomain":"who","access_rules":[],"delivery":{"upload_mb":5}}`); code != http.StatusOK {
		t.Errorf("what no label decides must stay editable: %d", code)
	}
	gone := func() bool {
		return !h.refuseLabelledDelete(httptest.NewRecorder(), httptest.NewRequest(http.MethodDelete, "/", nil), service.ID)
	}
	if gone() {
		t.Error("deleted although the container would bring it back")
	}
	h.goneSince(11 * time.Minute)
	if !gone() {
		t.Error("a service without its container cannot be removed")
	}
}

func TestServicesMadeFromAContainerFollowItsAddress(t *testing.T) {
	h := newContainerHub(t)
	service := &domain.Service{Name: "app", DomainID: h.site.ID, Path: "/", TargetURL: "https://172.17.0.2:80/ui", TLSMode: "offload", Enabled: true, NodeID: &h.node.ID}
	if err := h.services.Create(t.Context(), service); err != nil {
		t.Fatal(err)
	}
	if err := h.linkContainer(t.Context(), service, &serviceContainerRequest{Name: "whoami", Port: 80}); err != nil {
		t.Fatal(err)
	}
	moved := labelled("whoami", "172.17.0.7")
	h.report(moved)
	if got := h.all()[0].TargetURL; got != "https://172.17.0.7:80/ui" {
		t.Fatalf("got %s", got)
	}
	if list := h.list(); list.Containers[0].ServiceID == nil || *list.Containers[0].ServiceID != service.ID {
		t.Fatalf("not counted as published: %+v", list.Containers)
	}

	changed := h.all()[0]
	changed.TargetURL = "http://10.0.0.1"
	if err := h.services.Update(t.Context(), &changed); err != nil {
		t.Fatal(err)
	}
	h.report(moved)
	if got := h.all()[0].TargetURL; got != "http://10.0.0.1" || len(h.list().Services) != 0 {
		t.Fatalf("a target set by hand was changed to %s", got)
	}
}

func TestAServiceNeverShowsWhoeverGotTheAddressOfItsContainer(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com", "access", "public"))
	service := &domain.Service{Name: "app", DomainID: h.site.ID, Path: "/", TargetURL: "http://172.17.0.3:80", TLSMode: "offload", Enabled: true, NodeID: &h.node.ID}
	if err := h.services.Create(t.Context(), service); err != nil {
		t.Fatal(err)
	}
	if err := h.linkContainer(t.Context(), service, &serviceContainerRequest{Name: "app", Port: 80}); err != nil {
		t.Fatal(err)
	}
	stranger := func(name, address string) domain.Container {
		return domain.Container{Name: name, Ports: []domain.ContainerPort{tcpPort(address, 80, 80)}}
	}
	h.report(stranger("db-admin", "172.17.0.2"), stranger("other", "172.17.0.3"))
	if services := h.all(); services[0].Enabled || services[1].Enabled {
		t.Fatalf("another container is published: %+v", h.list().Services)
	}
	h.report(labelled("whoami", "172.17.0.8", "host", "who.example.com", "access", "public"), stranger("app", "172.17.0.9"))
	if services := h.all(); !services[0].Enabled || !services[1].Enabled || services[1].TargetURL != "http://172.17.0.9:80" {
		t.Fatalf("did not come back: %+v", h.list().Services)
	}
}

func TestContainerReportsAreCheckedAndStayWithTheirNode(t *testing.T) {
	h := newContainerHub(t)
	bad := labelled("bad", "10.0.0.1/x?")
	h.report(labelled("good", "my_app_1"), bad)
	list := h.list()
	if len(list.Containers) != 1 || list.Containers[0].Name != "good" || *list.Containers[0].NodeID != h.node.ID {
		t.Fatalf("got %+v", list.Containers)
	}
	if code, _ := h.call(h.handleHideContainer, fmt.Sprintf(`{"node_id":%d,"name":"good","hidden":true}`, h.node.ID)); code != http.StatusOK || !h.list().Containers[0].Hidden {
		t.Fatalf("not hidden: %d", code)
	}
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/nodes/%d/containers", h.node.ID), strings.NewReader(`{"containers":[]}`))
	req.Header.Set("Authorization", "Bearer WRONG")
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}

	h.allow(true)
	if err := h.nodes.Delete(t.Context(), h.node.ID); err != nil {
		t.Fatal(err)
	}
	if hosts, err := h.containers.store.Hosts(t.Context()); err != nil || len(hosts) != 0 {
		t.Fatalf("the permission outlives the node: %+v, %v", hosts, err)
	}
}

func TestAnUnreadableSocketDoesNotPauseAnything(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com"))
	h.goneSince(time.Hour)
	if err := h.takeContainers(t.Context(), h.node.ID, domain.ContainerReport{Error: "docker is not reachable"}, true); err != nil {
		t.Fatal(err)
	}
	if !h.all()[0].Enabled || h.list().Servers[0].Error == "" {
		t.Fatalf("got %+v", h.list().Servers)
	}
}

func TestRestartedHubTakesOverContainersAtOnce(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	server.monitoring = store.NewMonitorStore(server.db)
	if leads, err := server.leadsContainers(ctx); err != nil || !leads {
		t.Fatal(leads, err)
	}
	server.StopContainers(ctx)
	server.containers = newContainerBook(server.containers.store)
	if leads, err := server.leadsContainers(ctx); err != nil || !leads {
		t.Fatal(leads, err)
	}
}
