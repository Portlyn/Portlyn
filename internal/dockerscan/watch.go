package dockerscan

import (
	"context"
	"reflect"
	"time"

	"portlyn/internal/domain"
)

const (
	scanEvery   = 10 * time.Second
	reportEvery = 30 * time.Second
)

// Watch hands over the running containers when they change and at least every
// 30 seconds. report tells whether it got through. Without a socket Watch stays
// silent and keeps looking for one.
func Watch(ctx context.Context, report func(domain.ContainerReport) bool) {
	watch(ctx, scanEvery, reportEvery, Open, report)
}

func watch(ctx context.Context, scanEvery, reportEvery time.Duration, open func() (*Scanner, error), report func(domain.ContainerReport) bool) {
	ticker := time.NewTicker(scanEvery)
	defer ticker.Stop()
	var last domain.ContainerReport
	var lastAt time.Time
	for {
		if next, ok := scanOnce(ctx, open); ok && ctx.Err() == nil {
			if time.Since(lastAt) >= reportEvery || !reflect.DeepEqual(next, last) {
				if report(next) {
					last, lastAt = next, time.Now()
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func scanOnce(ctx context.Context, open func() (*Scanner, error)) (domain.ContainerReport, bool) {
	scanner, err := open()
	if err != nil {
		return domain.ContainerReport{Error: err.Error()}, true
	}
	if scanner == nil {
		return domain.ContainerReport{}, false
	}
	defer scanner.client.CloseIdleConnections()
	containers, err := scanner.Scan(ctx)
	if err != nil {
		return domain.ContainerReport{Error: err.Error()}, true
	}
	return domain.ContainerReport{Containers: containers}, true
}
