package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/backup"
	"portlyn/internal/domain"
	"portlyn/internal/monitor"
	"portlyn/internal/store"
)

func TestAlertsAreSentencesForPeople(t *testing.T) {
	began := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	event := func(kind string, ok bool, reason, detail string) monitor.Event {
		return monitor.Event{Check: monitor.Check{Kind: kind, Name: "nas", OK: ok, Reason: reason, Detail: detail}, Since: began, Until: began.Add(130 * time.Minute)}
	}
	cases := []struct {
		event  monitor.Event
		behind int
		action string
		want   string
	}{
		{event("service", false, "", "dial tcp 10.0.0.1:80: connect: connection refused"), 0, "service_down", "nas does not answer. Nothing runs at its address."},
		{event("service", false, "", "returned status 502"), 0, "service_down", "nas does not answer. It answers with error 502."},
		{event("service", true, "", ""), 0, "service_up", "nas answers again after 2 hours."},
		{event("node", false, "", ""), 4, "node_down", "The node nas is offline. 4 services behind it cannot be reached."},
		{event("node", false, "", ""), 0, "node_down", "The node nas is offline."},
		{event("node", true, "", ""), 4, "node_up", "The node nas is back after 2 hours."},
		{event("certificate", false, "expires", ""), 0, "certificate_failed", "The certificate for nas is about to expire and was not renewed."},
		{event("update", false, "", ""), 0, "update_available", "Portlyn nas is available."},
	}
	for _, c := range cases {
		if action, message := alert(c.event, c.behind); action != c.action || message != c.want {
			t.Errorf("%s %q, want %s %q", action, message, c.action, c.want)
		}
	}
	if _, listed := store.DefaultWebhookEvents["service_down"]; !listed {
		t.Error("webhooks without a selection must hear about outages")
	}
}

func TestTheServiceListAnswersFromTheLastRound(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	asked := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { asked++; w.WriteHeader(http.StatusOK) }))
	defer target.Close()

	site := &domain.Domain{Name: "example.com", Type: "root"}
	if err := server.domains.Create(ctx, site); err != nil {
		t.Fatal(err)
	}
	long := time.Now().UTC().Add(-time.Hour)
	item := &domain.Service{Name: "app", DomainID: site.ID, Path: "/", TargetURL: target.URL, TLSMode: "offload", Enabled: true, LastDeployedAt: &long}
	if err := server.services.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	server.monitoring = store.NewMonitorStore(server.db)

	health := func() serviceHealthInfo {
		items, err := server.services.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return server.lastServicesHealth(ctx, items)[item.ID]
	}
	if got := health(); got.Status != "healthy" || asked != 1 {
		t.Fatalf("a service nobody checked yet must be asked: %+v, asked %d times", got, asked)
	}

	since := time.Now().UTC().Add(-20 * time.Minute)
	state := domain.MonitorState{Kind: domain.MonitorKindService, TargetID: item.ID, OK: false, Since: since, Reason: "target_probe_failed", Detail: "connection refused", CheckedAt: time.Now().UTC().Add(time.Second)}
	if err := server.monitoring.SaveRound(ctx, []domain.MonitorState{state}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := health(); got.Status != "unhealthy" || got.Since == nil || asked != 1 {
		t.Fatalf("%+v, asked %d times", got, asked)
	}

	state.CheckedAt = time.Now().UTC().Add(-10 * time.Minute)
	if err := server.monitoring.SaveRound(ctx, []domain.MonitorState{state}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := health(); got.Status != "healthy" || asked != 2 {
		t.Fatalf("an old result was shown as the present: %+v, asked %d times", got, asked)
	}
}

func TestChecksCoverServicesNodesAndCertificates(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()
	server.cfg.NodeOfflineAfter = 2 * time.Minute
	old, now := time.Now().UTC().Add(-time.Hour), time.Now().UTC()

	node := &domain.Node{Name: "nas", LastHeartbeatAt: &old}
	if err := server.nodes.Create(ctx, node); err != nil {
		t.Fatal(err)
	}
	if err := server.nodes.Create(ctx, &domain.Node{Name: "never seen"}); err != nil {
		t.Fatal(err)
	}
	site := &domain.Domain{Name: "example.com", Type: "root"}
	if err := server.domains.Create(ctx, site); err != nil {
		t.Fatal(err)
	}
	for _, item := range []*domain.Service{
		{Name: "fresh", DomainID: site.ID, Path: "/", TargetURL: "http://127.0.0.1:1", TLSMode: "offload", Enabled: true, LastDeployedAt: &now, NodeID: &node.ID},
		{Name: "paused", DomainID: site.ID, Subdomain: "b", Path: "/", TargetURL: "http://127.0.0.1:1", TLSMode: "offload", LastDeployedAt: &old},
	} {
		enabled := item.Enabled
		if err := server.services.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
		item.Enabled = enabled
		if err := server.services.Update(ctx, item); err != nil {
			t.Fatal(err)
		}
	}
	for name, expires := range map[string]time.Time{"soon.example.com": now.Add(48 * time.Hour), "fine.example.com": now.Add(60 * 24 * time.Hour)} {
		if err := server.certificates.Create(ctx, &domain.Certificate{DomainID: site.ID, PrimaryDomain: name, Type: "single", Status: "issued", ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}

	checks, err := server.monitorChecks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, check := range checks {
		state := "ok"
		if !check.OK {
			state = "failed"
		}
		if check.Settling {
			state = "settling"
		}
		got = append(got, check.Name+" "+state)
	}
	if list := strings.Join(got, ", "); len(got) != 4 || !strings.HasPrefix(list, "fresh settling, nas failed") || !strings.Contains(list, "soon.example.com failed") || !strings.Contains(list, "fine.example.com ok") {
		t.Fatal(list)
	}
}

func TestAFailedBackupIsReported(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	action, message := alert(monitor.Event{Kind: domain.MonitorKindBackup, Detail: "no space left on device"}, 0)
	if action != "backup_failed" || message != "The nightly backup could not be written: no space left on device" {
		t.Fatalf("%s %q", action, message)
	}
	server.SetBackups(backup.NewKeeper(backup.KeeperOptions{DB: server.db, Dir: t.TempDir(), Keep: 7}))
	checks, err := server.monitorChecks(t.Context())
	if err != nil || len(checks) != 0 {
		t.Fatalf("reported before the first copy: %+v %v", checks, err)
	}
}
