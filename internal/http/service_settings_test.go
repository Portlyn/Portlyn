package http

import (
	"testing"

	"portlyn/internal/domain"
)

func TestSettingsThatWouldCloseAServiceAreRefused(t *testing.T) {
	hours := func(change func(*domain.AccessWindow)) domain.Service {
		window := domain.AccessWindow{DaysOfWeek: []string{"monday"}, StartTime: "09:00", EndTime: "18:00", Timezone: "Europe/Berlin"}
		change(&window)
		return domain.Service{AccessWindows: domain.AccessWindowList{window}}
	}
	if err := validateServiceSettings(hours(func(*domain.AccessWindow) {})); err != nil {
		t.Fatal(err)
	}
	for name, item := range map[string]domain.Service{
		"time zone":       hours(func(w *domain.AccessWindow) { w.Timezone = "Europe/Berln" }),
		"empty time":      hours(func(w *domain.AccessWindow) { w.StartTime = "" }),
		"unknown day":     hours(func(w *domain.AccessWindow) { w.DaysOfWeek = []string{"montag"} }),
		"allowed network": {IPAllowlist: domain.JSONStringSlice{"192.168.1.0/33"}},
		"blocked network": {IPBlocklist: domain.JSONStringSlice{"home"}},
		"rule source":     {AccessRules: domain.AccessRuleList{{Action: domain.AccessRuleDeny, Sources: []string{"10.0.0.0/99"}}}},
	} {
		if err := validateServiceSettings(item); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
