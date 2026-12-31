package monitor

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/store/storetest"
)

type fixture struct {
	*Monitor
	store  *store.MonitorStore
	checks []Check
	events []Event
	now    time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "portlyn.db")
	storetest.Migrated(t, path)
	db, err := store.NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: path})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	f := &fixture{store: store.NewMonitorStore(db), now: time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)}
	f.Monitor = f.another()
	f.cleaned = f.now
	return f
}

func (f *fixture) another() *Monitor {
	return New(Options{
		Store:  f.store,
		Checks: func(context.Context) ([]Check, error) { return f.checks, nil },
		Tell:   func(_ context.Context, events []Event) { f.events = append(f.events, events...) },
		Now:    func() time.Time { return f.now },
	})
}

func (f *fixture) round(t *testing.T, checks ...Check) []Event {
	t.Helper()
	f.checks, f.events = checks, nil
	f.now = f.now.Add(interval)
	if err := f.Round(context.Background()); err != nil {
		t.Fatal(err)
	}
	return f.events
}

func service(id uint, ok bool) Check {
	return Check{Kind: domain.MonitorKindService, ID: id, Name: "app", OK: ok, Latency: 12 * time.Millisecond}
}

func node(id uint, ok bool) Check {
	return Check{Kind: domain.MonitorKindNode, ID: id, Name: "homeserver", OK: ok}
}

func TestAServiceIsReportedOnceAndWhenItIsBack(t *testing.T) {
	f := newFixture(t)
	f.round(t, service(1, true))
	if events := f.round(t, service(1, false)); len(events) != 0 {
		t.Fatalf("one lost answer woke people up: %+v", events)
	}
	began := f.now
	if events := f.round(t, service(1, false)); len(events) != 1 || events[0].OK || !events[0].Since.Equal(began) {
		t.Fatalf("%+v, want one event since %s", events, began)
	}
	if events := f.round(t, service(1, false)); len(events) != 0 {
		t.Fatalf("told twice: %+v", events)
	}
	if events := f.round(t, service(1, true)); len(events) != 1 || !events[0].OK || !events[0].Since.Equal(began) || !events[0].Until.Equal(f.now) {
		t.Fatalf("%+v", events)
	}
	if events := f.round(t, service(1, true)); len(events) != 0 {
		t.Fatalf("%+v", events)
	}
}

func TestAnOfflineNodeIsOneMessageNotTen(t *testing.T) {
	f := newFixture(t)
	behind := func(id uint, ok bool) Check { c := service(id, ok); c.Node = 7; return c }
	f.round(t, node(7, true), behind(1, true), behind(2, true))
	events := f.round(t, node(7, false), behind(1, false), behind(2, false))
	events = append(events, f.round(t, node(7, false), behind(1, false), behind(2, false))...)
	events = append(events, f.round(t, node(7, false), behind(1, false), behind(2, false))...)
	if len(events) != 1 || events[0].Kind != domain.MonitorKindNode {
		t.Fatalf("%+v", events)
	}
	events = f.round(t, node(7, true), behind(1, true), behind(2, false))
	if len(events) != 1 || events[0].Kind != domain.MonitorKindNode || !events[0].OK {
		t.Fatalf("%+v", events)
	}
	if events = f.round(t, node(7, true), behind(1, true), behind(2, false)); len(events) != 1 || events[0].ID != 2 {
		t.Fatalf("the service that stayed away must be reported now: %+v", events)
	}
}

func TestAChangedServiceGetsTimeToStart(t *testing.T) {
	f := newFixture(t)
	fresh := service(1, false)
	fresh.Settling = true
	for range 4 {
		if events := f.round(t, fresh); len(events) != 0 {
			t.Fatalf("%+v", events)
		}
	}
	if hours, _ := f.store.Uptime(context.Background(), 1, f.now.Add(-time.Hour)); len(hours) != 0 {
		t.Fatalf("waiting counted as an outage: %+v", hours)
	}
}

func TestANewVersionIsAnnouncedOncePerVersion(t *testing.T) {
	f := newFixture(t)
	release := func(version string) Check {
		return Check{Kind: domain.MonitorKindUpdate, ID: 1, Name: version, Detail: version, OK: version == ""}
	}
	if events := f.round(t, release("1.8.0")); len(events) != 1 {
		t.Fatalf("%+v", events)
	}
	if events := f.round(t, release("1.8.0")); len(events) != 0 {
		t.Fatalf("%+v", events)
	}
	if events := f.round(t, release("1.8.1")); len(events) != 1 || events[0].Name != "1.8.1" {
		t.Fatalf("%+v", events)
	}
}

func TestHistoryAddsUpAndForgetsDeletedServices(t *testing.T) {
	f := newFixture(t)
	f.round(t, service(1, true), service(2, true))
	f.round(t, service(1, false), service(2, true))
	f.round(t, service(1, true))
	hours, err := f.store.Uptime(context.Background(), 1, f.now.Add(-2*time.Hour))
	if err != nil || len(hours) != 1 || hours[0].Checks != 3 || hours[0].Failures != 1 || hours[0].LatencyMs != 24 {
		t.Fatalf("%+v, %v", hours, err)
	}
	states, err := f.store.States(context.Background())
	if err != nil || len(states) != 1 || states[0].TargetID != 1 {
		t.Fatalf("%+v, %v", states, err)
	}
}

func TestOnlyOneHubChecks(t *testing.T) {
	f := newFixture(t)
	f.round(t, service(1, true))
	second := f.another()
	f.checks = []Check{service(1, false)}
	for range 3 {
		if err := second.Round(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	states, _ := f.store.States(context.Background())
	if len(states) != 1 || !states[0].OK || len(f.events) != 0 {
		t.Fatalf("the second hub checked as well: %+v %+v", states, f.events)
	}
}
