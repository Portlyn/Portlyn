package proxy

import (
	"encoding/json"
	"net/netip"
	"os"
	"testing"

	"portlyn/internal/domain"
)

func readJSON(t *testing.T, path string, into any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// The dashboard offers these rules, here they meet the paths of the real apps.
func TestRulesForMobileApps(t *testing.T) {
	var apps map[string]struct{ Admin, Open []string }
	readJSON(t, "../../frontend/lib/app-rules.json", &apps)
	var known map[string]struct{ Sources, App, Admin []string }
	readJSON(t, "testdata/app_rules.json", &known)

	for name, app := range apps {
		t.Run(name, func(t *testing.T) {
			paths := known[name]
			if len(paths.Sources) == 0 || len(paths.App) == 0 || len(paths.Admin) == 0 {
				t.Fatal("nothing is known about the paths of this app")
			}
			rules, err := compileAccessRules([]domain.AccessRule{
				{Action: domain.AccessRuleAuthenticate, Paths: app.Admin},
				{Action: domain.AccessRuleAllow, Paths: app.Open},
			})
			if err != nil {
				t.Fatal(err)
			}
			open := func(path string) bool {
				rule := matchAccessRule(rules, netip.MustParseAddr("203.0.113.5"), normalizePath(path))
				return rule != nil && rule.Action == domain.AccessRuleAllow
			}
			for _, path := range paths.App {
				if !open(path) {
					t.Errorf("the app cannot reach %s", path)
				}
			}
			for _, path := range paths.Admin {
				if open(path) {
					t.Errorf("%s is open to everybody", path)
				}
			}
		})
	}
}
