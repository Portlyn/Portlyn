package proxy

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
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
	var apps map[string]struct {
		Admin, Open []string
		Changes     []struct{ Methods, Paths []string }
	}
	readJSON(t, "../../frontend/lib/app-rules.json", &apps)
	var known map[string]struct {
		Sources, App, Admin []string
		AdminCalls          []string `json:"admin_calls"`
	}
	readJSON(t, "testdata/app_rules.json", &known)

	for name, app := range apps {
		t.Run(name, func(t *testing.T) {
			paths := known[name]
			if len(paths.Sources) == 0 || len(paths.App) == 0 || len(paths.Admin) == 0 {
				t.Fatal("nothing is known about the paths of this app")
			}
			offered := []domain.AccessRule{{Action: domain.AccessRuleAuthenticate, Paths: app.Admin}}
			for _, change := range app.Changes {
				offered = append(offered, domain.AccessRule{Action: domain.AccessRuleAuthenticate, Paths: change.Paths, Methods: change.Methods})
			}
			rules, err := compileAccessRules(append(offered, domain.AccessRule{Action: domain.AccessRuleAllow, Paths: app.Open}))
			if err != nil {
				t.Fatal(err)
			}
			open := func(path string, methods ...string) bool {
				request := ruleRequest{Addr: netip.MustParseAddr("203.0.113.5"), Path: normalizePath(path), Methods: methods}
				rule, _ := matchAccessRule(limits.Checker{}, rules, request)
				return rule != nil && rule.Action == domain.AccessRuleAllow
			}
			for _, path := range paths.App {
				if !open(path, http.MethodGet) {
					t.Errorf("the app cannot reach %s", path)
				}
			}
			for _, path := range paths.Admin {
				if open(path, http.MethodGet) || open(path, http.MethodPost) {
					t.Errorf("%s is open to everybody", path)
				}
			}
			for _, call := range paths.AdminCalls {
				method, path, _ := strings.Cut(call, " ")
				if open(path, method) || open(path, http.MethodPost, method) {
					t.Errorf("%s is open to everybody", call)
				}
				if !open(path, http.MethodGet) {
					t.Errorf("the app cannot read %s", path)
				}
			}
		})
	}
}
