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
	closedPaused      = "paused"
	closedMaintenance = "maintenance"

	pausedRetry      = 10 * time.Minute
	maintenanceRetry = 5 * time.Minute
)

// standby says whether a service answers at all right now.
type standby struct {
	domain.Maintenance
	Paused bool
	Exempt limits.Rules
}

func compileStandby(config RouteConfig) (standby, error) {
	networks := config.Delivery.Maintenance.Networks
	return standby{Maintenance: config.Delivery.Maintenance, Paused: config.Paused, Exempt: maintenanceExempt(networks)}, checkAddressLists(networks)
}

func maintenanceExempt(networks []string) limits.Rules {
	rules := limits.ParseLists(networks, nil)
	rules.AllowOnly = true
	return rules
}

// PassesMaintenance tells whether an address may enter during maintenance.
func PassesMaintenance(checker limits.Checker, maintenance domain.Maintenance, client netip.Addr) bool {
	return checker.CheckNetworks(maintenanceExempt(maintenance.Networks), client) == ""
}

// closedFor says why a visitor does not reach a service that is paused or under
// maintenance. It is empty when the service is open.
func (m *Manager) closedFor(route Route, client netip.Addr) string {
	if route.Standby.Paused {
		return closedPaused
	}
	if !route.Standby.On || m.limits.CheckNetworks(route.Standby.Exempt, client) == "" {
		return ""
	}
	return closedMaintenance
}

// refusalOutcome is for the request log, a closed service refuses nobody in particular.
func refusalOutcome(reason string) string {
	if reason == closedPaused || reason == closedMaintenance {
		return "closed"
	}
	return "denied"
}

func refuseClosed(w http.ResponseWriter, r *http.Request, route Route, reason string) {
	if reason == closedMaintenance {
		refuseForMaintenance(w, r, route)
		return
	}
	w.Header().Set("Retry-After", retryAfter(pausedRetry))
	refuse(w, r, http.StatusServiceUnavailable, "paused", "the service is paused", visitorPage{Title: say("page.paused", "service", route.ServiceName), Text: say("page.tryLater"), Retry: true})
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
	page := visitorPage{Title: say("page.maintenance", "service", route.ServiceName), Text: verbatim(route.Standby.Text), Retry: true, Reload: 60}
	until := route.Standby.Until
	if until == nil || !until.After(now) {
		return page
	}
	location, err := time.LoadLocation(route.Standby.Timezone)
	if err != nil {
		location = time.UTC
	}
	end := until.In(location)
	clock := end.Format("15:04 MST")
	switch today := now.In(location); {
	case end.YearDay() == today.YearDay() && end.Year() == today.Year():
		page.Note = say("page.backAt", "time", clock)
	case end.Sub(today) < 6*24*time.Hour:
		page.Note = onDay("page.backOnDay", end)
	default:
		page.Note = say("page.backOnDate", "date", end.Format(time.DateOnly), "time", clock)
	}
	return page
}
