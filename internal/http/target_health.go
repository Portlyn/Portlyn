package http

import (
	"context"
	"fmt"
	"io"
	stdhttp "net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/monitor"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

const (
	healthAsleep = "asleep"
	// healthNotChecked is the reason of services that nobody may ask.
	healthNotChecked = "not_checked"
	// followChecks is how soon a hub hears what the checking hub found out.
	followChecks = 5 * time.Second
	startsWithin = 10 * time.Minute
)

// evaluateTargetsHealth asks every target. One that answers is enough.
func (s *Server) evaluateTargetsHealth(ctx context.Context, item domain.Service) serviceHealthInfo {
	targets := item.AllTargets()
	results := make([]serviceHealthInfo, len(targets))
	var wg sync.WaitGroup
	for i, target := range targets {
		wg.Go(func() { results[i] = s.evaluateTargetHealth(ctx, item, target) })
	}
	wg.Wait()
	all := make(map[uint]serviceHealthInfo, len(targets))
	for i, target := range targets {
		all[target.ID] = results[i]
	}
	return summarizeTargets(targets, all)
}

func (s *Server) evaluateTargetHealth(ctx context.Context, item domain.Service, target domain.ServiceTarget) serviceHealthInfo {
	view := item.At(target)
	if target.NodeID != nil {
		if _, ok := domain.ResolveNodeTarget(view, target.URL); !ok {
			return serviceHealthInfo{Status: "unhealthy", Reason: "node_without_tunnel", Error: "the node has no tunnel", CheckedAt: time.Now().UTC()}
		}
	}
	health := s.evaluateServiceHealth(ctx, view)
	if health.Status == "unhealthy" && target.MAC != "" && !awake(target, health.Error) {
		health.Status, health.Reason = healthAsleep, healthAsleep
	}
	return health
}

// awake is a machine that answers although the app on it does not. Right after
// waking up it may still be starting the app.
func awake(target domain.ServiceTarget, problem string) bool {
	return strings.Contains(problem, "returned status") || (strings.Contains(problem, "refused") && !wokenLately(target, time.Now()))
}

func wokenLately(target domain.ServiceTarget, now time.Time) bool {
	return target.WokenAt != nil && now.Sub(*target.WokenAt) < startsWithin
}

func summarizeTargets(targets []domain.ServiceTarget, all map[uint]serviceHealthInfo) serviceHealthInfo {
	summary := all[targets[0].ID]
	for _, target := range targets {
		if health := all[target.ID]; health.Status == "healthy" {
			summary = health
			break
		} else if health.Status == healthAsleep && summary.Status != healthAsleep {
			summary = health
		}
	}
	summary.Targets = all
	return summary
}

func (c HTTPHealthTarget) hasOwnCheck() bool { return c.Path != "" || c.Status != 0 }

func probeOwnCheck(ctx context.Context, client *stdhttp.Client, target HTTPHealthTarget) error {
	address, err := url.Parse(strings.TrimSpace(target.URL))
	if err != nil {
		return err
	}
	if target.Path != "" {
		wanted, err := url.ParseRequestURI(target.Path)
		if err != nil {
			return err
		}
		address.Path, address.RawPath, address.RawQuery = wanted.Path, wanted.RawPath, wanted.RawQuery
	}
	req, err := stdhttp.NewRequestWithContext(ctx, stdhttp.MethodGet, address.String(), nil)
	if err != nil {
		return err
	}
	applyProbeHeaders(req, target)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if target.Status == 0 && resp.StatusCode < stdhttp.StatusInternalServerError || resp.StatusCode == target.Status {
		return nil
	}
	return fmt.Errorf("returned status %d", resp.StatusCode)
}

type stateKey struct {
	kind string
	id   uint
}

func (s *Server) knownStates(ctx context.Context) map[stateKey]domain.MonitorState {
	known := make(map[stateKey]domain.MonitorState)
	if s.monitoring == nil {
		return known
	}
	states, err := s.monitoring.States(ctx)
	if err != nil {
		return known
	}
	for _, state := range states {
		known[stateKey{state.Kind, state.TargetID}] = state
	}
	return known
}

// checkIsDue leaves services alone that want fewer checks. As long as a target
// failed, the service is looked after in every round, so that visitors get back
// to it. One that may just be asleep has time, unless somebody woke it.
func checkIsDue(item domain.Service, known map[stateKey]domain.MonitorState, now time.Time) bool {
	state, seen := known[stateKey{domain.MonitorKindService, item.ID}]
	if item.HealthInterval <= minHealthInterval || !seen || item.Resting() != "" || item.LastDeployedAt == nil {
		return true
	}
	if state.CheckedAt.Before(*item.LastDeployedAt) || (!state.OK && state.Reason != healthAsleep) {
		return true
	}
	for _, target := range item.Targets {
		if state, seen := known[stateKey{domain.MonitorKindTarget, target.ID}]; !seen || state.OK {
			continue
		} else if state.Reason != healthAsleep || wokenLately(target, now) {
			return true
		}
	}
	return now.Sub(state.CheckedAt) >= time.Duration(item.HealthInterval)*time.Second-minHealthInterval*time.Second/2
}

func infoFromState(state domain.MonitorState) serviceHealthInfo {
	info := serviceHealthInfo{Status: "healthy", Reason: "target_reachable", CheckedAt: state.CheckedAt, Since: &state.Since}
	if !state.OK {
		info.Status, info.Reason, info.Error = "unhealthy", state.Reason, state.Detail
		if state.Reason == healthAsleep {
			info.Status = healthAsleep
		}
	}
	return info
}

// targetChecks reports single targets only while another one keeps the service up.
func targetChecks(item domain.Service, health serviceHealthInfo, settling bool) []monitor.Check {
	if len(item.Targets) == 0 {
		return nil
	}
	checks := make([]monitor.Check, 0, len(item.Targets))
	for _, target := range item.AllTargets() {
		info := health.Targets[target.ID]
		check := monitor.Check{Kind: domain.MonitorKindTarget, ID: target.ID, Name: target.Address(), Service: item.Name, ServiceID: item.ID, OK: info.Status == "healthy", Reason: info.Reason, Detail: info.Error}
		if target.NodeID != nil {
			check.Node = *target.NodeID
		}
		check.Settling = !check.OK && (settling || health.Status != "healthy" || info.Status == healthAsleep)
		checks = append(checks, check)
	}
	return checks
}

func keptChecks(item domain.Service) []monitor.Check {
	checks := []monitor.Check{{Kind: domain.MonitorKindService, ID: item.ID, Kept: true}}
	for _, target := range item.Targets {
		checks = append(checks, monitor.Check{Kind: domain.MonitorKindTarget, ID: target.ID, Kept: true})
	}
	return checks
}

// followTargets keeps the proxy of this hub up to date, whichever hub checks.
func (s *Server) followTargets(ctx context.Context, states *store.MonitorStore) {
	ticker := time.NewTicker(followChecks)
	defer ticker.Stop()
	for {
		if found, err := states.TargetStates(ctx); err == nil {
			checks := make(map[uint]proxy.TargetCheck, len(found))
			for _, state := range found {
				checks[state.TargetID] = proxy.TargetCheck{OK: state.OK, CheckedAt: state.CheckedAt}
			}
			s.proxy.SetTargetChecks(checks)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
