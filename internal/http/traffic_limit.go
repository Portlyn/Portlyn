package http

import (
	"context"
	"fmt"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/monitor"
)

const (
	trafficNearPercent = 80
	trafficFullPercent = 100
	gigabyte           = 1_000_000_000
)

// trafficChecks compares this month with the limit. They recover by themselves
// with the next month, which is no news.
func (s *Server) trafficChecks(ctx context.Context, now time.Time) ([]monitor.Check, error) {
	settings, err := s.appSettings.Get(ctx)
	if err != nil || settings.TrafficLimitGB <= 0 {
		return nil, err
	}
	used, err := s.traffic.Volume(ctx, monthStart(now))
	if err != nil {
		return nil, err
	}
	percent := used / (int64(settings.TrafficLimitGB) * gigabyte / 100)
	check := func(threshold int64) monitor.Check {
		return monitor.Check{
			Kind: domain.MonitorKindTraffic, ID: uint(threshold), Name: fmt.Sprintf("%d GB", settings.TrafficLimitGB),
			OK: percent < threshold, Reason: "limit", Detail: fmt.Sprintf("%d%% of %d GB", percent, settings.TrafficLimitGB),
		}
	}
	near, full := check(trafficNearPercent), check(trafficFullPercent)
	// Whoever is past the limit does not need to hear that it is close.
	near.Settling = !full.OK
	return []monitor.Check{near, full}, nil
}

func trafficAlert(event monitor.Event) (action, message string) {
	if event.ID >= trafficFullPercent {
		return "traffic_limit_reached", "This month's traffic went over the limit of " + event.Name + "."
	}
	return "traffic_limit_near", fmt.Sprintf("This month's traffic reached %d%% of the limit of %s.", trafficNearPercent, event.Name)
}
