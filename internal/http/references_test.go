package http

import (
	"testing"

	"portlyn/internal/domain"
)

func TestWhatDoesNotExistCannotBeNamed(t *testing.T) {
	api := newRulesServer(t)
	const target = `"target_url":"http://10.0.0.5:8080"`
	for _, call := range []struct {
		method, path, body string
		status             int
	}{
		{"POST", "/services", `{` + publicService + `,"service_group_ids":[77]}`, 400},
		{"POST", "/services", `{` + publicService + `,"node_id":77}`, 400},
		{"POST", "/services", `{` + publicService + `,"targets":[{` + target + `,"node_id":77}]}`, 400},
		{"POST", "/services", `{` + publicService + `}`, 201},
		{"PATCH", "/services/1", `{"service_group_ids":[77]}`, 400},
		{"PATCH", "/services/1", `{"node_id":77}`, 400},
		{"PUT", "/services", `{` + publicService + `,"service_group_ids":[77]}`, 400},
		{"POST", "/service-groups", `{"name":"family","default_access_policy":{"access_mode":"public"},"service_ids":[77]}`, 400},
		{"POST", "/service-groups", `{"name":"family","default_access_policy":{"access_mode":"public"},"service_ids":[1]}`, 201},
		{"PATCH", "/service-groups/1", `{"service_ids":[77]}`, 400},
		{"POST", "/service-groups/77/services", `{"service_id":1}`, 404},
		{"POST", "/service-groups/1/services", `{"service_id":77}`, 404},
		{"DELETE", "/service-groups/1/services/77", ``, 404},
		{"PATCH", "/services/1", `{"service_group_ids":[1]}`, 200},
	} {
		if status := api.call(call.method, call.path, call.body, nil); status != call.status {
			t.Errorf("%s %s %s: %d, want %d", call.method, call.path, call.body, status, call.status)
		}
	}
	var groups []domain.ServiceGroup
	if err := api.server.db.Preload("Services").Find(&groups).Error; err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Name != "family" || len(groups[0].Services) != 1 {
		t.Errorf("groups %+v", groups)
	}
}
