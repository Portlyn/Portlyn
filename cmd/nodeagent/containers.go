package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"portlyn/internal/dockerscan"
	"portlyn/internal/domain"
)

const (
	maxContainerReport   = 512 << 10
	containerUnsupported = 10 * time.Minute
)

type containerReporter struct {
	client *http.Client
	url    string
	token  string
	// targetsChanged is called when the hub moved a service to another address.
	targetsChanged func()

	pausedUntil time.Time
	lastFailure string
}

func watchContainers(ctx context.Context, client *http.Client, api string, state *agentState, targetsChanged func()) {
	reporter := &containerReporter{
		client: client, url: fmt.Sprintf("%s/api/v1/nodes/%d/containers", api, state.NodeID),
		token: state.HeartbeatToken, targetsChanged: targetsChanged,
	}
	dockerscan.Watch(ctx, reporter.send)
}

func (c *containerReporter) send(report domain.ContainerReport) bool {
	if time.Now().Before(c.pausedUntil) {
		return false
	}
	changed, status, err := c.post(report)
	if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
		log.Print("the hub is too old for containers")
		c.pausedUntil = time.Now().Add(containerUnsupported)
		return false
	}
	if err != nil {
		if err.Error() != c.lastFailure {
			log.Printf("report containers: %v", err)
		}
		c.lastFailure = err.Error()
		return false
	}
	c.lastFailure = ""
	if changed {
		c.targetsChanged()
	}
	return true
}

func (c *containerReporter) post(report domain.ContainerReport) (bool, int, error) {
	body, err := encodeContainers(report)
	if err != nil {
		return false, 0, err
	}
	req, err := http.NewRequest(http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return false, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.client.Do(req)
	if err != nil {
		return false, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, resp.StatusCode, fmt.Errorf("hub answered %s", resp.Status)
	}
	var result struct {
		TargetsChanged bool `json:"targets_changed"`
	}
	err = json.NewDecoder(resp.Body).Decode(&result)
	return result.TargetsChanged, resp.StatusCode, err
}

// encodeContainers leaves out the last containers until the hub accepts the size.
func encodeContainers(report domain.ContainerReport) ([]byte, error) {
	for {
		body, err := json.Marshal(report)
		if err != nil || len(body) <= maxContainerReport {
			return body, err
		}
		report.Containers = report.Containers[:len(report.Containers)*3/4]
	}
}
