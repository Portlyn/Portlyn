package proxy

import (
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

const (
	pausedRetry      = 10 * time.Minute
	maintenanceRetry = 5 * time.Minute
)

// standby says whether a service answers at all right now.
type standby struct {
	domain.Maintenance
	Paused bool
	Exempt []netip.Prefix
}

func compileStandby(config RouteConfig) (standby, error) {
	exempt, err := compileCIDRs(config.Delivery.Maintenance.Networks)
	return standby{Maintenance: config.Delivery.Maintenance, Paused: config.Paused, Exempt: exempt}, err
}

// closedFor says why a visitor does not reach a service that is paused or under
// maintenance. It is empty when the service is open.
func (m *Manager) closedFor(r *http.Request, route Route) string {
	if route.Standby.Paused {
		return "paused"
	}
	if !route.Standby.On {
		return ""
	}
	if client, err := m.realClientIP(r); err == nil && limits.Contains(route.Standby.Exempt, client) {
		return ""
	}
	return "maintenance"
}

func refuseClosed(w http.ResponseWriter, r *http.Request, route Route, reason string) {
	if reason == "maintenance" {
		refuseForMaintenance(w, r, route)
		return
	}
	w.Header().Set("Retry-After", retryAfter(pausedRetry))
	refuse(w, r, http.StatusServiceUnavailable, "paused", "the service is paused", visitorPage{Title: route.ServiceName + " is paused", Text: "Try again later.", Retry: true})
}

func refuseForMaintenance(w http.ResponseWriter, r *http.Request, route Route) {
	now := time.Now()
	wait := maintenanceRetry
	if until := route.Standby.Until; until != nil && until.After(now) {
		wait = until.Sub(now)
	}
	w.Header().Set("Retry-After", retryAfter(wait))
	refuse(w, r, http.StatusServiceUnavailable, "maintenance", firstNonEmpty(route.Standby.Text, "the service is under maintenance"), maintenancePage(route, now))
}

func retryAfter(wait time.Duration) string {
	return strconv.Itoa(int(math.Ceil(wait.Seconds())))
}

func maintenancePage(route Route, now time.Time) visitorPage {
	page := visitorPage{Title: route.ServiceName + " is under maintenance", Text: route.Standby.Text, Retry: true, Reload: 60}
	until := route.Standby.Until
	if until == nil || !until.After(now) {
		return page
	}
	location, err := time.LoadLocation(route.Standby.Timezone)
	if err != nil {
		location = time.UTC
	}
	end := until.In(location)
	switch today := now.In(location); {
	case end.YearDay() == today.YearDay() && end.Year() == today.Year():
		page.Note = end.Format("Expected back at 15:04 MST")
	case end.Sub(today) < 6*24*time.Hour:
		page.Note = end.Format("Expected back Monday at 15:04 MST")
	default:
		page.Note = end.Format("Expected back on 2 January at 15:04 MST")
	}
	return page
}
