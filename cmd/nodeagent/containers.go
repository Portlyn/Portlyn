package main

import (
	"context"
	"encoding/json"
	"errors"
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

type containerReport struct {
	domain.ContainerReport
	taken chan bool
}

// containerReports remembers how the last report went.
type containerReports struct {
	pausedUntil time.Time
	lastFailure string
}

func watchContainers(ctx context.Context, found chan<- containerReport) {
	dockerscan.Watch(ctx, func(report domain.ContainerReport) bool {
		item := containerReport{report, make(chan bool, 1)}
		select {
		case found <- item:
			return <-item.taken
		case <-ctx.Done():
			return false
		}
	})
}

func (a *agent) reportContainers(ctx context.Context, report domain.ContainerReport) bool {
	now := time.Now()
	if a.withdrawn || now.Before(a.pausedUntil) || now.Before(a.containers.pausedUntil) {
		return false
	}
	err := a.hub.containers(ctx, a.state, shortened(report))
	var status *statusError
	switch {
	case err == nil:
		a.containers.lastFailure = ""
		return true
	case errors.As(err, &status) && (status.code == http.StatusNotFound || status.code == http.StatusMethodNotAllowed):
		log.Print("the hub is too old for containers")
		a.containers.pausedUntil = now.Add(containerUnsupported)
	case err.Error() != a.containers.lastFailure && ctx.Err() == nil:
		log.Printf("report containers: %v", err)
		a.containers.lastFailure = err.Error()
	}
	return false
}

// shortened leaves out the last containers until the hub accepts the size.
func shortened(report domain.ContainerReport) domain.ContainerReport {
	for {
		body, err := json.Marshal(report)
		if err != nil || len(body) <= maxContainerReport {
			return report
		}
		report.Containers = report.Containers[:len(report.Containers)*3/4]
	}
}
