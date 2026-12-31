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
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Errorf("got %q", r.Header.Get("Authorization"))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"targets_changed":true}`))
	}))
	defer hub.Close()
	refreshed := 0
	reporter := &containerReporter{client: hub.Client(), url: hub.URL, token: "secret", targetsChanged: func() { refreshed++ }}
	if reporter.send(domain.ContainerReport{}) || reporter.send(domain.ContainerReport{}) || asked != 1 {
		t.Fatalf("an old hub was asked %d times", asked)
	}

	status = http.StatusOK
	reporter = &containerReporter{client: hub.Client(), url: hub.URL, token: "secret", targetsChanged: func() { refreshed++ }}
	if !reporter.send(domain.ContainerReport{}) || refreshed != 1 {
		t.Fatalf("new targets were fetched %d times", refreshed)
	}
}

func TestContainerReportsStaySmall(t *testing.T) {
	report := domain.ContainerReport{}
	for range 300 {
		report.Containers = append(report.Containers, domain.Container{Name: strings.Repeat("x", 250), Image: strings.Repeat("y", 500), Labels: map[string]string{"host": strings.Repeat("z", 1500)}})
	}
	body, err := encodeContainers(report)
	if err != nil || len(body) > maxContainerReport {
		t.Fatalf("%d bytes, %v", len(body), err)
	}
	var sent domain.ContainerReport
	if err := json.Unmarshal(body, &sent); err != nil || len(sent.Containers) < 100 {
		t.Fatalf("%d containers left, %v", len(sent.Containers), err)
	}
}
