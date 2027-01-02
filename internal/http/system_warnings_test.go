package http

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

// The dashboard goes through the lists without asking whether they are there.
func TestOverviewWithoutWarningsHasEmptyLists(t *testing.T) {
	api := newRulesServer(t)
	api.server.proxy = proxy.NewManager(store.NewRoutingStore(api.server.db), nil, nil, nil, nil, nil, nil, proxy.ManagerOptions{})
	settings := `{"smtp_enabled":true,"smtp_host":"mail.example.com","smtp_port":587,"smtp_from_email":"hub@example.com","require_mfa_for_admins":false}`
	if status := api.call(http.MethodPatch, "/settings/auth", settings, nil); status != http.StatusOK {
		t.Fatal(status)
	}
	var overview json.RawMessage
	if status := api.call(http.MethodGet, "/system/overview", "", &overview); status != http.StatusOK {
		t.Fatal(status)
	}
	if !strings.Contains(string(overview), `"config":[]`) {
		t.Errorf("%s", overview)
	}
	if before, _, found := strings.Cut(string(overview), "null"); found {
		t.Errorf("null after %s", before[max(0, len(before)-80):])
	}
}
