package http

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/monitor"
)

func TestARedirectHasNoTargets(t *testing.T) {
	f := newTargetsFixture(t)
	created := f.call(http.MethodPost, "/api/v1/services", f.body(fmt.Sprintf(`"targets":[{"url":"http://127.0.0.1:1","node_id":%d,"mac":"00:11:22:aa:bb:cc"},{"url":"http://127.0.0.1:2"}],"spread_targets":true`, f.node.ID)), 201)
	path := fmt.Sprintf("/api/v1/services/%d", created.ID)
	f.call(http.MethodPatch, path, `{"targets":[{"url":"http://127.0.0.1:1"}],"delivery":{"redirect":{}}}`, 400)
	moved := f.call(http.MethodPatch, path, `{"target_url":"https://new.example.net","delivery":{"redirect":{}}}`, 200)
	if moved.Status != "redirect" || len(moved.Targets) != 0 || moved.NodeID != nil || moved.SpreadTargets {
		t.Fatalf("%+v", moved)
	}
	stored, err := f.services.GetByID(t.Context(), created.ID)
	if err != nil || len(stored.Targets) != 0 {
		t.Fatalf("%+v %v", stored, err)
	}
	if named := f.call(http.MethodPatch, path, fmt.Sprintf(`{"name":"pictures","node_id":%d}`, f.node.ID), 200); named.NodeID != nil {
		t.Fatal("a redirect went behind a node")
	}
	f.call(http.MethodPut, "/api/v1/services", f.body(`"targets":[{"url":"http://127.0.0.1:1"},{"url":"http://127.0.0.1:2"}]`), 400)
	f.call(http.MethodPost, "/api/v1/services", f.body(`"path":"/a","target_url":"http://169.254.169.254","targets":[{"url":"http://127.0.0.1:1"}]`), 201)

	back := f.call(http.MethodPatch, path, `{"targets":[{"url":"http://127.0.0.1:1"},{"url":"http://127.0.0.1:2"}],"delivery":{"redirect":null}}`, 200)
	if len(back.Targets) != 2 || back.TargetURL != "http://127.0.0.1:1" {
		t.Fatalf("%+v", back)
	}
}

func TestNobodyChecksWhatVisitorsDoNotReach(t *testing.T) {
	for name, rest := range map[string]func(*domain.Service){
		"paused":      func(item *domain.Service) { item.Enabled = false },
		"maintenance": func(item *domain.Service) { item.Delivery.Maintenance.On = true },
		"redirect":    func(item *domain.Service) { item.Delivery.Redirect = &domain.ServiceRedirect{} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newTargetsFixture(t)
			item := f.service([]domain.ServiceTarget{{URL: "http://127.0.0.1:1"}, {URL: "http://127.0.0.1:2"}}, func(item *domain.Service) { item.HealthInterval = 900 })
			round := monitor.New(monitor.Options{Store: f.monitoring, Checks: f.monitorChecks})
			if err := round.Round(t.Context()); err != nil {
				t.Fatal(err)
			}
			rest(&item)
			if err := f.services.Update(t.Context(), &item); err != nil {
				t.Fatal(err)
			}
			if err := f.db.Exec("UPDATE monitor_states SET ok = ?, checked_at = ?", true, time.Now().UTC().Add(time.Minute)).Error; err != nil {
				t.Fatal(err)
			}
			if checks, err := f.monitorChecks(t.Context()); err != nil || len(checks) != 0 {
				t.Fatalf("%+v %v", checks, err)
			}
			if info := f.lastServicesHealth(t.Context(), []domain.Service{item})[item.ID]; info.Status != name {
				t.Fatalf("%+v", info)
			}
		})
	}
}
