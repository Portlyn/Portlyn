package http

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
)

// limitColumns makes SQLite refuse what does not fit, as PostgreSQL does.
func (h *containerHub) limitColumns() {
	h.t.Helper()
	for _, statement := range []string{
		`CREATE TRIGGER problem_limit BEFORE UPDATE ON service_containers WHEN length(NEW.problem) > 255 BEGIN SELECT RAISE(ABORT, 'value too long'); END`,
		`CREATE TRIGGER name_refused BEFORE INSERT ON services WHEN NEW.name = 'refused' BEGIN SELECT RAISE(ABORT, 'refused'); END`,
	} {
		if err := h.db.Exec(statement).Error; err != nil {
			h.t.Fatal(err)
		}
	}
}

func TestALongReasonStillPausesTheService(t *testing.T) {
	h := newContainerHub(t)
	h.limitColumns()
	h.allow(true)
	h.report(labelled("aa", "172.17.0.2", "host", "a.example.com", "access", "public"), labelled("bb", "172.17.0.3", "host", "b.example.com"))
	h.report(labelled("aa", "172.17.0.2", "host", strings.Repeat("a", 250)+".org"), labelled("bb", "172.17.0.4", "host", "b.example.com"))
	services := h.all()
	if services[0].Enabled || h.list().Services[0].Problem == "" {
		t.Errorf("still published: %+v", h.list().Services[0])
	}
	if services[1].TargetURL != "http://172.17.0.4:80" {
		t.Errorf("the other container was held up: %s", services[1].TargetURL)
	}
}

func TestAContainerThatCannotBeSavedHoldsNobodyUp(t *testing.T) {
	h := newContainerHub(t)
	h.limitColumns()
	h.allow(true)
	h.report(labelled("aa", "172.17.0.2", "host", "a.example.com", "name", "refused"), labelled("bb", "172.17.0.3", "host", "b.example.com"))
	if services := h.all(); len(services) != 1 || services[0].Name != "bb" {
		t.Fatalf("got %+v", services)
	}
	if list := h.list(); list.Containers[0].Problem == "" {
		t.Error("the container shows no reason")
	}
}

func TestAReportThatWasCutOffIsStillApplied(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("aa", "172.17.0.2", "host", "a.example.com", "access", "public"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_ = h.takeContainers(ctx, h.node.ID, domain.ContainerReport{Containers: []domain.Container{{Name: "aa"}}}, true)
	if h.all()[0].Enabled {
		t.Fatal("still published without its label")
	}
}

func TestSteadyContainersAreNotLookedUpAgain(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	lookups := 0
	before := targetHostResolver
	targetHostResolver = func(string) ([]netip.Addr, error) {
		lookups++
		return nil, context.DeadlineExceeded
	}
	t.Cleanup(func() { targetHostResolver = before })
	for range 3 {
		h.report(labelled("aa", "aa", "host", "a.example.com"))
	}
	if lookups != 1 || len(h.all()) != 1 {
		t.Fatalf("%d lookups, %d services", lookups, len(h.all()))
	}
}

func TestAServiceResumedByHandCanBePausedAgain(t *testing.T) {
	h := newContainerHub(t)
	service := &domain.Service{Name: "app", DomainID: h.site.ID, Path: "/", TargetURL: "http://172.17.0.2:80", TLSMode: "offload", Enabled: true, NodeID: &h.node.ID}
	if err := h.services.Create(t.Context(), service); err != nil {
		t.Fatal(err)
	}
	if err := h.linkContainer(t.Context(), service, &serviceContainerRequest{Name: "app", Port: 80}); err != nil {
		t.Fatal(err)
	}
	own := domain.Container{Name: "app", Ports: []domain.ContainerPort{tcpPort("172.17.0.2", 80, 80)}}
	stranger := own
	stranger.Name = "stranger"
	set := func(enabled bool) {
		item := h.all()[0]
		item.Enabled = enabled
		if err := h.services.Update(t.Context(), &item); err != nil {
			t.Fatal(err)
		}
	}
	h.report(stranger)
	set(true)
	h.report(own)
	if link := h.list().Services[0]; link.Problem != "" || link.Paused {
		t.Errorf("the container is back: %+v", link)
	}
	set(false)
	h.report(own)
	if h.all()[0].Enabled {
		t.Fatal("a service somebody paused was turned on again")
	}
}

func TestOnlyOneContainerInheritsAService(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("old", "172.17.0.2", "host", "a.example.com"))
	h.goneSince(time.Minute)
	h.report(labelled("aa", "172.17.0.3", "host", "a.example.com"), labelled("bb", "172.17.0.4", "host", "a.example.com"))
	if got := h.all(); len(got) != 1 || got[0].TargetURL != "http://172.17.0.3:80" {
		t.Fatalf("got %+v", got)
	}
}

func TestTurningLabelsOffIgnoresOldReports(t *testing.T) {
	h := newContainerHub(t)
	service := &domain.Service{Name: "app", DomainID: h.site.ID, Path: "/", TargetURL: "http://172.17.0.2:80", TLSMode: "offload", Enabled: true, NodeID: &h.node.ID}
	if err := h.services.Create(t.Context(), service); err != nil {
		t.Fatal(err)
	}
	if err := h.linkContainer(t.Context(), service, &serviceContainerRequest{Name: "app", Port: 80}); err != nil {
		t.Fatal(err)
	}
	h.containers.put(h.node.ID, containerServer{
		containers: []domain.Container{{Name: "app", Ports: []domain.ContainerPort{tcpPort("172.17.0.99", 80, 80)}}},
		reportedAt: time.Now().Add(-time.Hour),
	})
	h.allow(false)
	if got := h.all()[0].TargetURL; got != "http://172.17.0.2:80" {
		t.Fatalf("moved to %s by an old report", got)
	}
}

func TestLabelsDoNotLeadToBlockedAddresses(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("aa", "169.254.169.254", "host", "a.example.com"))
	if list := h.list(); len(h.all()) != 0 || !strings.Contains(list.Containers[0].Problem, "blocked") {
		t.Fatalf("got %+v", list.Containers)
	}
	h.report(labelled("aa", "172.17.0.2", "host", "a.example.com"))
	h.report(labelled("aa", "169.254.169.254", "host", "a.example.com"))
	if service := h.all()[0]; service.Enabled || service.TargetURL != "http://172.17.0.2:80" {
		t.Fatalf("got %+v", service)
	}
}
