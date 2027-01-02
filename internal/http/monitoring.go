package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/monitor"
	"portlyn/internal/store"
)

const (
	// A new target reaches a node with its next poll, which may take a minute.
	settleBehindNode = 90 * time.Second
	settleHere       = 15 * time.Second
	stateFreshFor    = 2 * time.Minute
	certificateAlarm = 7 * 24 * time.Hour
)

func (s *Server) StartMonitoring(ctx context.Context, states *store.MonitorStore) {
	s.monitoring = states
	s.proxy.SetWaker(s.wakeForVisitor)
	go s.followTargets(ctx, states)
	monitor.New(monitor.Options{Store: states, Checks: s.monitorChecks, Tell: s.tellAlerts, Logger: s.logger}).Start(ctx)
}

// lastServicesHealth answers from the latest round of checks. Only services that
// it does not cover yet are asked right away.
func (s *Server) lastServicesHealth(ctx context.Context, items []domain.Service) map[uint]serviceHealthInfo {
	known := s.knownStates(ctx)
	results := make(map[uint]serviceHealthInfo, len(items))
	unknown := make([]domain.Service, 0, len(items))
	for _, item := range items {
		state, ok := known[stateKey{domain.MonitorKindService, item.ID}]
		ok = ok && time.Since(state.CheckedAt) < stateFreshFor+time.Duration(item.HealthInterval)*time.Second
		if !ok || item.Resting() != "" || item.LastDeployedAt == nil || state.CheckedAt.Before(*item.LastDeployedAt) || state.CheckedAt.Before(item.UpdatedAt) {
			unknown = append(unknown, item)
			continue
		}
		info := infoFromState(state)
		for _, target := range item.Targets {
			if state, ok := known[stateKey{domain.MonitorKindTarget, target.ID}]; ok {
				if info.Targets == nil {
					info.Targets = make(map[uint]serviceHealthInfo, len(item.Targets))
				}
				info.Targets[target.ID] = infoFromState(state)
			}
		}
		results[item.ID] = info
	}
	for id, info := range s.evaluateServicesHealth(ctx, unknown) {
		results[id] = info
	}
	return results
}

func (s *Server) monitorChecks(ctx context.Context) ([]monitor.Check, error) {
	services, err := s.services.List(ctx)
	if err != nil {
		return nil, err
	}
	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return nil, err
	}
	certificates, err := s.certificates.List(ctx)
	if err != nil {
		return nil, err
	}

	checks := make([]monitor.Check, 0, len(services)+len(nodes)+len(certificates)+1)
	known := s.knownStates(ctx)
	due := make([]domain.Service, 0, len(services))
	for _, item := range services {
		if checkIsDue(item, known, time.Now()) {
			due = append(due, item)
		} else {
			checks = append(checks, keptChecks(item)...)
		}
	}
	health := s.evaluateServicesHealth(ctx, due)
	for _, item := range due {
		info := health[item.ID]
		if info.Status != "healthy" && info.Status != "unhealthy" && info.Status != healthAsleep {
			continue
		}
		check := monitor.Check{Kind: domain.MonitorKindService, ID: item.ID, Name: item.Name, OK: info.Status == "healthy", Reason: info.Reason, Detail: info.Error, Latency: info.Latency}
		settle := settleHere
		if slices.ContainsFunc(item.AllTargets(), func(target domain.ServiceTarget) bool { return target.NodeID != nil }) {
			settle = settleBehindNode
		}
		if node := item.OnlyNode(); node != nil {
			check.Node = *node
		}
		settling := time.Since(*item.LastDeployedAt) < settle
		check.Settling = !check.OK && (settling || info.Status == healthAsleep)
		checks = append(checks, check)
		checks = append(checks, targetChecks(item, info, settling)...)
	}
	view := s.tunnelView(ctx)
	for i := range nodes {
		s.evaluateNodeStatus(&nodes[i], view)
		if nodes[i].LastHeartbeatAt == nil {
			continue
		}
		checks = append(checks, monitor.Check{Kind: domain.MonitorKindNode, ID: nodes[i].ID, Name: nodes[i].Name, OK: nodes[i].Status == domain.NodeStatusOnline, Reason: "offline"})
	}
	for _, item := range certificates {
		left := time.Until(item.ExpiresAt)
		failed := item.Status == domain.CertificateStatusFailed
		if item.ExpiresAt.IsZero() && !failed {
			continue
		}
		check := monitor.Check{Kind: domain.MonitorKindCertificate, ID: item.ID, Name: item.PrimaryDomain, OK: !failed && left > certificateAlarm, Detail: item.LastError, Reason: "failed"}
		if !item.ExpiresAt.IsZero() && left <= certificateAlarm {
			check.Reason = "expires"
		}
		checks = append(checks, check)
	}
	if s.updates != nil {
		if status := s.updates.Status(ctx); status.UpdateAvailable {
			checks = append(checks, monitor.Check{Kind: domain.MonitorKindUpdate, ID: 1, Name: status.LatestVersion, Detail: status.LatestVersion})
		}
	}
	if s.backups != nil && s.backups.Enabled() {
		failure := s.backups.Failure()
		if copies, err := s.backups.List(); failure != "" || (err == nil && len(copies) > 0) {
			checks = append(checks, monitor.Check{Kind: domain.MonitorKindBackup, ID: 1, Name: "backup", OK: failure == "", Reason: "failed", Detail: failure})
		}
	}
	limits, err := s.trafficChecks(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	return append(checks, limits...), nil
}

var statusInError = regexp.MustCompile(`returned status (\d{3})`)

func plainServiceError(text string) string {
	lower := strings.ToLower(text)
	contains := func(parts ...string) bool {
		for _, part := range parts {
			if strings.Contains(lower, part) {
				return true
			}
		}
		return false
	}
	if match := statusInError.FindStringSubmatch(text); match != nil {
		return "It answers with error " + match[1] + "."
	}
	switch {
	case contains("connection refused"):
		return "Nothing runs at its address."
	case contains("no such host", "could not be resolved"):
		return "Its host name is unknown."
	case contains("certificate", "x509"):
		return "Its certificate is not trusted."
	default:
		return "No answer in time."
	}
}

// alert turns an event into the name for the audit log and a sentence.
func alert(event monitor.Event, behindNode int) (action, message string) {
	duration := ""
	if event.OK {
		duration = " after " + roughDuration(event.Until.Sub(event.Since))
	}
	switch event.Kind {
	case domain.MonitorKindService:
		if event.OK {
			return "service_up", event.Name + " answers again" + duration + "."
		}
		return "service_down", event.Name + " does not answer. " + plainServiceError(event.Detail)
	case domain.MonitorKindTarget:
		if event.OK {
			return "target_up", event.Name + " answers again for " + event.Service + duration + "."
		}
		return "target_down", event.Name + " does not answer. " + event.Service + " runs on another target."
	case domain.MonitorKindNode:
		if event.OK {
			return "node_up", "The node " + event.Name + " is back" + duration + "."
		}
		message = "The node " + event.Name + " is offline."
		if behindNode > 0 {
			message += fmt.Sprintf(" %s behind it cannot be reached.", countOf(behindNode, "service"))
		}
		return "node_down", message
	case domain.MonitorKindCertificate:
		switch {
		case event.OK:
			return "certificate_recovered", "The certificate for " + event.Name + " is valid again."
		case event.Reason == "expires":
			return "certificate_failed", "The certificate for " + event.Name + " is about to expire and was not renewed."
		default:
			return "certificate_failed", "The certificate for " + event.Name + " could not be issued."
		}
	case domain.MonitorKindBackup:
		if event.OK {
			return "backup_recovered", "The nightly backup works again."
		}
		return "backup_failed", "The nightly backup could not be written: " + event.Detail
	case domain.MonitorKindTraffic:
		return trafficAlert(event)
	default:
		return "update_available", "Portlyn " + strings.TrimPrefix(event.Name, "v") + " is available."
	}
}

func countOf(amount int, noun string) string {
	if amount == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", amount, noun)
}

func roughDuration(value time.Duration) string {
	switch {
	case value < 90*time.Second:
		return "a minute"
	case value < 90*time.Minute:
		return countOf(int(value.Round(time.Minute).Minutes()), "minute")
	case value < 36*time.Hour:
		return countOf(int(value.Round(time.Hour).Hours()), "hour")
	default:
		return countOf(int(value.Round(24*time.Hour).Hours()/24), "day")
	}
}

func (s *Server) tellAlerts(ctx context.Context, events []monitor.Event) {
	behind := make(map[uint]int)
	if services, err := s.services.List(ctx); err == nil {
		for _, item := range services {
			if node := item.OnlyNode(); node != nil && item.Resting() == "" {
				behind[*node]++
			}
		}
	}
	messages := make([]string, 0, len(events))
	for _, event := range events {
		if (event.Kind == domain.MonitorKindUpdate || event.Kind == domain.MonitorKindTraffic) && event.OK {
			continue
		}
		affected := 0
		if event.Kind == domain.MonitorKindNode {
			affected = behind[event.ID]
		}
		action, message := alert(event, affected)
		messages = append(messages, message)
		id := event.ID
		details := map[string]any{"name": event.Name, "message": message, "since": event.Since}
		if !event.OK && event.Detail != "" {
			details["reason"] = event.Detail
		}
		kind := event.Kind
		if kind == domain.MonitorKindTarget {
			kind, id = domain.MonitorKindService, event.ServiceID
		}
		if err := s.audit.Log(ctx, nil, action, kind, &id, details); err != nil {
			s.logger.Warn("alert could not be recorded", "action", action, "error", err)
		}
	}
	settings, err := s.appSettings.Get(ctx)
	if err != nil || len(settings.AlertEmails) == 0 || len(messages) == 0 || !s.auth.CanSendMail(ctx) {
		return
	}
	subject := strings.TrimSuffix(strings.SplitAfterN(messages[0], ". ", 2)[0], ".")
	if len(messages) > 1 {
		subject = countOf(len(messages), "message") + " from Portlyn"
	}
	go func() {
		if err := s.auth.SendMessage(context.WithoutCancel(ctx), settings.AlertEmails, strings.TrimSuffix(strings.TrimSpace(subject), "."), strings.Join(messages, "\n")); err != nil {
			s.logger.Warn("alert email could not be sent", "error", err)
		}
	}()
}

type uptimeResponse struct {
	Hours []domain.UptimeHour `json:"hours"`
}

func (s *Server) handleServiceUptime(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadService(w, r)
	if !ok {
		return
	}
	response := uptimeResponse{Hours: []domain.UptimeHour{}}
	if s.monitoring != nil {
		hours, err := s.monitoring.Uptime(r.Context(), item.ID, time.Now().Add(-monitor.KeepUptime))
		if err != nil {
			s.internalError(w, err)
			return
		}
		response.Hours = hours
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

type alertSettings struct {
	Emails     []string `json:"emails"`
	EmailReady bool     `json:"email_ready"`
}

type updateAlertSettingsRequest struct {
	Emails []string `json:"emails" validate:"max=20,dive,required,email,max=255"`
}

func (s *Server) handleGetAlertSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, alertSettings{Emails: append([]string{}, settings.AlertEmails...), EmailReady: s.auth.CanSendMail(r.Context())})
}

func (s *Server) handleUpdateAlertSettings(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req updateAlertSettingsRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	emails := make(domain.JSONStringSlice, 0, len(req.Emails))
	for _, email := range req.Emails {
		emails = append(emails, strings.ToLower(strings.TrimSpace(email)))
	}
	settings.AlertEmails = normalizeStringList(emails)
	if err := s.appSettings.Upsert(r.Context(), settings); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "update", "app_settings", nil, map[string]any{"alert_emails": settings.AlertEmails})
	writeJSON(w, stdhttp.StatusOK, alertSettings{Emails: append([]string{}, settings.AlertEmails...), EmailReady: s.auth.CanSendMail(r.Context())})
}

func (s *Server) handleTestAlerts(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if len(settings.AlertEmails) == 0 {
		writeError(w, stdhttp.StatusBadRequest, "no_recipients", "nobody gets messages by email yet")
		return
	}
	err = s.auth.SendMessage(r.Context(), settings.AlertEmails, "Test message from Portlyn", "Outages will arrive like this.")
	switch {
	case errors.Is(err, auth.ErrSMTPNotConfigured):
		writeError(w, stdhttp.StatusConflict, "smtp_not_configured", "no email server is set up")
	case err != nil:
		writeError(w, stdhttp.StatusBadGateway, "smtp_delivery_failed", err.Error())
	default:
		writeJSON(w, stdhttp.StatusOK, map[string]any{"ok": true})
	}
}
