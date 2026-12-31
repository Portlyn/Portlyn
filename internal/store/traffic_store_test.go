package store

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/domain"
)

func TestTrafficOfSeveralHubsAddsUp(t *testing.T) {
	trafficOfSeveralHubsAddsUp(t, newMigrationTestDB(t))
}

func TestPostgresTrafficOfSeveralHubsAddsUp(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	trafficOfSeveralHubsAddsUp(t, db)
}

func trafficOfSeveralHubsAddsUp(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	traffic := NewTrafficStore(db)
	now := time.Date(2026, 12, 31, 10, 20, 0, 0, time.UTC)
	hour := hourOf(now)
	row := func(kind, target string, hour, requests, bytes int64) domain.TrafficHour {
		return domain.TrafficHour{Hour: hour, Kind: kind, Target: target, Requests: requests, Errors: 1, BytesOut: bytes}
	}
	for _, hub := range []string{"a", "b"} {
		err := traffic.Add(ctx, []domain.TrafficHour{
			row("service", "1", hour, 5, 100), row("service", "1", hour-1, 1, 10), row("service", "0", hour, 9, 1000),
			row("country", "DE", hour, 5, 100), row("port", "1", hour, 2, 50), row("service", "2", hour-1000, 7, 7),
		}, []domain.TrafficVisitors{{Day: hour / 24, Target: "1", Hub: hub, Sketch: []byte{1}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := traffic.Add(ctx, nil, []domain.TrafficVisitors{{Day: hour / 24, Target: "1", Hub: "a", Sketch: []byte{1, 2}}}); err != nil {
		t.Fatal(err)
	}

	since := now.Add(-2 * time.Hour)
	hours, err := traffic.Hours(ctx, "", since)
	if err != nil || len(hours) != 2 || hours[1].Requests != 10 || hours[1].Errors != 2 || hours[1].BytesOut != 200 {
		t.Fatalf("%+v %v", hours, err)
	}
	if hours, _ = traffic.Hours(ctx, "2", since); len(hours) != 0 {
		t.Fatalf("%+v", hours)
	}
	sums, err := traffic.Targets(ctx, since)
	if err != nil || len(sums) != 4 || sums[0].Kind != "country" || sums[3].Requests != 12 {
		t.Fatalf("%+v %v", sums, err)
	}
	if total, err := traffic.Volume(ctx, since); err != nil || total != 220+2000+100 {
		t.Fatalf("%d %v", total, err)
	}
	rows, err := traffic.Visitors(ctx, "1", since)
	if err != nil || len(rows) != 2 || len(rows[0].Sketch) != 2 {
		t.Fatalf("%+v %v", rows, err)
	}
	if err := traffic.DropBefore(ctx, now.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if total, _ := traffic.Volume(ctx, time.Unix(0, 0)); total != 0 {
		t.Fatalf("%d bytes stayed", total)
	}
}

func TestTheRequestLogIsOnAfterAnUpdate(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	settings := NewAppSettingsStore(db)
	if err := settings.SeedDefaults(ctx, config.Config{FrontendBaseURL: "https://portlyn.example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, "0021_traffic"); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasColumn(&domain.AppSettings{}, "request_log_days") {
		t.Fatal("the old version would not have this column")
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	item, err := settings.Get(ctx)
	if err != nil || item.RequestLogDisabled || item.RequestLogDays != 7 || item.RequestLogAddresses != "full" || item.TrafficLimitGB != 0 || item.FrontendBaseURL == "" {
		t.Fatalf("%+v %v", item, err)
	}
}
