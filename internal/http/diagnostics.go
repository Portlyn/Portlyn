package http

import (
	"encoding/json"
	stdhttp "net/http"
	"net/netip"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type denialEvent struct {
	ID         uint      `json:"id"`
	Timestamp  time.Time `json:"timestamp"`
	RequestID  string    `json:"request_id"`
	Method     string    `json:"method"`
	Host       string    `json:"host"`
	Path       string    `json:"path"`
	StatusCode int       `json:"status_code"`
	LatencyMs  int64     `json:"latency_ms"`
	RemoteAddr string    `json:"remote_addr"`
	UserAgent  string    `json:"user_agent"`
	Outcome    string    `json:"outcome"`
	Reason     string    `json:"reason"`
	UserID     *uint     `json:"user_id,omitempty"`
}

func (s *Server) handleListServiceDenials(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadService(w, r)
	if !ok {
		return
	}
	limit := parseIntQuery(r, "limit", 20)
	if limit <= 0 || limit > 100 {
		limit = 20
	}

	resourceID := item.ID
	params := store.AuditListParams{
		ResourceType: "service",
		ResourceID:   &resourceID,
		ActionLike:   "proxy_access",
		Limit:        200,
		Offset:       0,
	}
	items, _, err := s.auditStore.List(r.Context(), params)
	if err != nil {
		s.internalError(w, err)
		return
	}

	out := make([]denialEvent, 0, limit)
	for _, log := range items {
		if len(out) >= limit {
			break
		}
		details := parseDetailString(log.Details)
		outcome := stringFromMap(details, "outcome")
		if outcome != "denied" && outcome != "not_found" {
			continue
		}
		out = append(out, denialEvent{
			ID:         log.ID,
			Timestamp:  log.Timestamp,
			RequestID:  log.RequestID,
			Method:     log.Method,
			Host:       log.Host,
			Path:       log.Path,
			StatusCode: log.StatusCode,
			LatencyMs:  log.LatencyMs,
			RemoteAddr: log.RemoteAddr,
			UserAgent:  log.UserAgent,
			Outcome:    outcome,
			Reason:     stringFromMap(details, "reason"),
			UserID:     log.UserID,
		})
	}

	writeJSON(w, stdhttp.StatusOK, map[string]any{
		"items": out,
		"limit": limit,
	})
}

func parseDetailString(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func stringFromMap(m map[string]any, key string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func matchesCIDRList(addr netip.Addr, values domain.JSONStringSlice) bool {
	for _, raw := range values {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.Contains(trimmed, "/") {
			if prefix, err := netip.ParsePrefix(trimmed); err == nil {
				if prefix.Contains(addr) {
					return true
				}
			}
			continue
		}
		if other, err := netip.ParseAddr(trimmed); err == nil && other == addr {
			return true
		}
	}
	return false
}

func windowMatchesAt(windows domain.AccessWindowList, at time.Time) bool {
	for _, window := range windows {
		location := time.UTC
		if strings.TrimSpace(window.Timezone) != "" {
			if loaded, err := time.LoadLocation(window.Timezone); err == nil {
				location = loaded
			}
		}
		local := at.In(location)
		if len(window.DaysOfWeek) > 0 {
			match := false
			weekday := strings.ToLower(local.Weekday().String())
			for _, day := range window.DaysOfWeek {
				if strings.ToLower(strings.TrimSpace(day)) == weekday {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		start, err := time.Parse("15:04", window.StartTime)
		if err != nil {
			continue
		}
		end, err := time.Parse("15:04", window.EndTime)
		if err != nil {
			continue
		}
		startMin := start.Hour()*60 + start.Minute()
		endMin := end.Hour()*60 + end.Minute()
		cur := local.Hour()*60 + local.Minute()
		if endMin >= startMin {
			if cur >= startMin && cur <= endMin {
				return true
			}
		} else {
			if cur >= startMin || cur <= endMin {
				return true
			}
		}
	}
	return false
}
