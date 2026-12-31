package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

func TestContainerReportsLeaveOldHubsAlone(t *testing.T) {
	status, asked := http.StatusNotFound, 0
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.Header.Get("Authorization") != "Bearer secret" || r.URL.Path != "/api/v1/nodes/3/containers" {
			t.Errorf("got %q at %s", r.Header.Get("Authorization"), r.URL.Path)
		}
		w.WriteHeader(status)
	}))
	defer hub.Close()
	newAgent := func() *agent {
		return &agent{hub: &hubClient{http: hub.Client(), api: hub.URL}, state: &agentState{NodeID: 3, HeartbeatToken: "secret"}}
	}
	old := newAgent()
	if old.reportContainers(t.Context(), domain.ContainerReport{}) || old.reportContainers(t.Context(), domain.ContainerReport{}) || asked != 1 {
		t.Fatalf("an old hub was asked %d times", asked)
	}
	status = http.StatusNoContent
	node := newAgent()
	if !node.reportContainers(t.Context(), domain.ContainerReport{}) {
		t.Fatal("the report did not get through")
	}
	node.withdrawn = true
	if node.reportContainers(t.Context(), domain.ContainerReport{}) || asked != 2 {
		t.Fatal("a node without its place still reports")
	}
}

func TestContainerReportsStaySmall(t *testing.T) {
	report := domain.ContainerReport{}
	for range 300 {
		report.Containers = append(report.Containers, domain.Container{Name: strings.Repeat("x", 250), Image: strings.Repeat("y", 500), Labels: map[string]string{"host": strings.Repeat("z", 1500)}})
	}
	sent := shortened(report)
	if body, err := json.Marshal(sent); err != nil || len(body) > maxContainerReport || len(sent.Containers) < 100 {
		t.Fatalf("%d containers in %d bytes, %v", len(sent.Containers), len(body), err)
	}
}
