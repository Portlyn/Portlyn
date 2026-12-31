package http

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestAContainerOnlyMovesTheFirstTarget(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(labelled("whoami", "172.17.0.2", "host", "who.example.com"))
	path := fmt.Sprintf("/api/v1/services/%d", h.all()[0].ID)
	settings := fmt.Sprintf(`{"targets":[{"url":"http://172.17.0.2:80","node_id":%d,"mac":"00:11:22:33:44:55"},{"url":"http://10.0.0.9","mac":"00:11:22:33:44:66"}],
		"spread_targets":true,"health_path":"/up","pass_host_header":true,"delivery":{"upload_mb":5,"maintenance":{"when_down":true}}}`, h.node.ID)
	if code := h.patch(path, settings); code != http.StatusOK {
		t.Fatalf("further targets: %d", code)
	}
	known := h.all()[0]
	h.report(labelled("whoami", "172.17.0.7", "host", "who.example.com"))
	moved := h.all()[0]
	if len(moved.Targets) != 2 || moved.TargetURL != "http://172.17.0.7:80" || !moved.Enabled {
		t.Fatalf("got %+v", moved)
	}
	first, second := moved.AllTargets()[0], moved.AllTargets()[1]
	if first.URL != moved.TargetURL || first.ID != known.Targets[0].ID || first.MAC != "00:11:22:33:44:55" || first.Port() != known.Targets[0].Port() {
		t.Errorf("first target %+v", first)
	}
	if second.URL != "http://10.0.0.9" || second.MAC != "00:11:22:33:44:66" || second.NodeID != nil {
		t.Errorf("second target %+v", second)
	}
	if !moved.SpreadTargets || moved.HealthPath != "/up" || !moved.PassHostHeader || moved.Delivery.UploadMB != 5 || !moved.Delivery.Maintenance.WhenDown {
		t.Errorf("settings are lost: %+v", moved)
	}
	stranger := domain.Container{Name: "other", Ports: []domain.ContainerPort{tcpPort("10.0.0.9", 80, 80)}}
	if service := serviceOfContainer(0, stranger, nil, h.all()); service == nil || *service != moved.ID {
		t.Error("a further target does not count as published")
	}
}

func TestPausesByHandAndByAContainerDoNotMix(t *testing.T) {
	own := labelled("whoami", "172.17.0.2", "host", "who.example.com")
	h := newContainerHub(t)
	h.allow(true)
	h.report(own)
	path := fmt.Sprintf("/api/v1/services/%d", h.all()[0].ID)
	vanish := func() {
		t.Helper()
		h.goneSince(11 * time.Minute)
		h.report()
		if h.all()[0].Enabled {
			t.Fatal("open without its container")
		}
	}
	set := func(enabled bool) {
		t.Helper()
		if code := h.patch(path, fmt.Sprintf(`{"enabled":%v}`, enabled)); code != http.StatusOK {
			t.Fatalf("got %d", code)
		}
	}
	open := func(want bool, when string) {
		t.Helper()
		if got := h.all()[0].Enabled; got != want {
			t.Fatalf("%s: enabled is %v", when, got)
		}
	}

	vanish()
	set(false)
	h.report(own)
	open(false, "paused by hand while the container was gone")
	set(true)
	open(true, "resumed by hand")

	vanish()
	if code := h.patch(path, `{"name":"Other"}`); code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	h.report(own)
	open(true, "the container is back")

	set(false)
	vanish()
	h.report(own)
	open(false, "paused by hand before the container was gone")

	set(true)
	vanish()
	link, err := h.containers.store.LinkOf(t.Context(), h.all()[0].ID)
	if err != nil || !link.Paused {
		t.Fatalf("%+v %v", link, err)
	}
	set(false)
	if err := h.containers.store.UpdateService(t.Context(), link, map[string]any{"enabled": true}); err != nil {
		t.Fatal(err)
	}
	open(false, "another hub saw the container at the same moment")
}

func TestReplacingAServiceKeepsThePauseOfItsContainer(t *testing.T) {
	h := newContainerHub(t)
	link := &domain.ServiceContainer{ServiceID: 5, Name: "app", Port: 80, Paused: true, SeenAt: time.Now()}
	if err := h.containers.store.SetLink(t.Context(), link); err != nil {
		t.Fatal(err)
	}
	h.db.Model(&domain.ServiceContainer{}).Where("service_id = 5").Update("paused", true)
	if err := h.containers.store.SetLink(t.Context(), &domain.ServiceContainer{ServiceID: 5, Name: "app", Port: 81, SeenAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if after, err := h.containers.store.LinkOf(t.Context(), 5); err != nil || !after.Paused || after.Port != 81 {
		t.Fatalf("%+v %v", after, err)
	}
}
