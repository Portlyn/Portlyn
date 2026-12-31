package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdhttp "net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/wake"
)

const (
	minHealthInterval = 30
	maxHealthInterval = 900
)

type serviceTargetRequest struct {
	ID     uint   `json:"id"`
	URL    string `json:"url" validate:"required,url,max=512"`
	NodeID *uint  `json:"node_id" validate:"omitempty,gt=0"`
	MAC    string `json:"mac" validate:"max=64"`
}

// serviceTargetFields belong to creating as well as to changing a service.
type serviceTargetFields struct {
	Targets        *[]serviceTargetRequest `json:"targets" validate:"omitempty,min=1,max=10,dive"`
	SpreadTargets  *bool                   `json:"spread_targets"`
	HealthPath     *string                 `json:"health_path" validate:"omitempty,max=255"`
	HealthStatus   *int                    `json:"health_status"`
	HealthInterval *int                    `json:"health_interval"`
	Delivery       json.RawMessage         `json:"delivery"`
}

// applyTargetFields answers the request itself when something is wrong. The
// first target is also what the service has as target_url and node_id.
func (s *Server) applyTargetFields(w stdhttp.ResponseWriter, ctx context.Context, item *domain.Service, current []domain.ServiceTarget, req serviceTargetFields) bool {
	if req.SpreadTargets != nil {
		item.SpreadTargets = *req.SpreadTargets
	}
	if req.HealthPath != nil {
		item.HealthPath = strings.TrimSpace(*req.HealthPath)
	}
	if req.HealthStatus != nil {
		item.HealthStatus = *req.HealthStatus
	}
	if req.HealthInterval != nil {
		item.HealthInterval = *req.HealthInterval
	}
	err := validateHealthCheck(*item)
	if err == nil {
		err = applyDelivery(item, req.Delivery)
	}
	redirect := item.Delivery.Redirect != nil
	if err == nil && redirect && req.Targets != nil {
		err = errors.New("a redirect has no targets, send its address as target_url")
	}
	if err == nil && req.Targets != nil {
		item.Targets, err = s.targetsFromRequest(ctx, current, *req.Targets)
	}
	var internal *storeFailure
	if errors.As(err, &internal) {
		s.internalError(w, internal.err)
		return false
	}
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return false
	}
	if redirect {
		item.Targets, item.NodeID, item.Node, item.SpreadTargets = nil, nil, nil, false
		return true
	}
	if req.Targets == nil {
		if len(item.Targets) > 0 {
			item.Targets = item.AllTargets()
		}
		return true
	}
	first := item.Targets[0]
	item.TargetURL, item.NodeID = first.URL, first.NodeID
	// A single target that needs no waking is a simple service. Rows that exist
	// stay, because the node listens on their ports.
	if len(item.Targets) == 1 && first.MAC == "" && (first.ID == 0 || first.TunnelPort != 0) {
		item.Targets = nil
	}
	return true
}

type storeFailure struct{ err error }

func (f *storeFailure) Error() string { return f.err.Error() }

func (s *Server) targetsFromRequest(ctx context.Context, current []domain.ServiceTarget, requests []serviceTargetRequest) ([]domain.ServiceTarget, error) {
	out := make([]domain.ServiceTarget, 0, len(requests))
	left := slices.Clone(current)
	for i, req := range requests {
		target := domain.ServiceTarget{URL: strings.TrimSpace(req.URL), NodeID: req.NodeID}
		if err := validateServiceTargetURL(target.URL); err != nil {
			return nil, fmt.Errorf("target %d: %w", i+1, err)
		}
		if strings.TrimSpace(req.MAC) != "" {
			mac, err := wake.ParseMAC(req.MAC)
			if err != nil {
				return nil, fmt.Errorf("target %d: %w", i+1, err)
			}
			target.MAC = mac
		}
		if req.NodeID != nil {
			node, err := s.nodes.GetByID(ctx, *req.NodeID)
			if errors.Is(err, store.ErrNotFound) {
				return nil, fmt.Errorf("target %d: node does not exist", i+1)
			}
			if err != nil {
				return nil, &storeFailure{err}
			}
			target.Node = node
		}
		if slices.ContainsFunc(out, func(other domain.ServiceTarget) bool { return sameAddress(other, target) }) {
			return nil, fmt.Errorf("target %d is listed twice", i+1)
		}
		known := slices.IndexFunc(left, func(other domain.ServiceTarget) bool { return req.ID != 0 && other.ID == req.ID })
		if known < 0 {
			known = slices.IndexFunc(left, func(other domain.ServiceTarget) bool { return sameAddress(other, target) })
		}
		if known >= 0 {
			target.ID, target.TunnelPort = left[known].ID, left[known].TunnelPort
			target.WokenAt, target.WakeMissed = left[known].WokenAt, left[known].WakeMissed
			left = slices.Delete(left, known, known+1)
		}
		out = append(out, target)
	}
	return out, nil
}

func sameAddress(a, b domain.ServiceTarget) bool {
	return a.URL == b.URL && a.SameNode(b.NodeID)
}

func validateHealthCheck(item domain.Service) error {
	if path := item.HealthPath; path != "" {
		parsed, err := url.ParseRequestURI(path)
		if err != nil || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || parsed.Host != "" || strings.ContainsFunc(path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
			return errors.New("health_path must be a path like /health")
		}
	}
	if item.HealthStatus != 0 && (item.HealthStatus < 100 || item.HealthStatus > 599) {
		return errors.New("health_status must be between 100 and 599")
	}
	if item.HealthInterval != 0 && (item.HealthInterval < minHealthInterval || item.HealthInterval > maxHealthInterval) {
		return fmt.Errorf("health_interval must be between %d and %d seconds", minHealthInterval, maxHealthInterval)
	}
	return nil
}

type serviceTargetResponse struct {
	ID        uint       `json:"id"`
	URL       string     `json:"url"`
	NodeID    *uint      `json:"node_id"`
	MAC       string     `json:"mac"`
	Status    string     `json:"status"`
	Error     string     `json:"error"`
	CheckedAt *time.Time `json:"checked_at"`
	WokenAt   *time.Time `json:"woken_at"`
}

func targetsResponse(item domain.Service, health serviceHealthInfo) []serviceTargetResponse {
	if item.Delivery.Redirect != nil {
		return []serviceTargetResponse{}
	}
	targets := item.AllTargets()
	out := make([]serviceTargetResponse, 0, len(targets))
	for _, target := range targets {
		entry := serviceTargetResponse{ID: target.ID, URL: target.URL, NodeID: target.NodeID, MAC: target.MAC, Status: "pending"}
		if !target.WakeMissed {
			entry.WokenAt = target.WokenAt
		}
		state, known := health.Targets[target.ID]
		if len(item.Targets) == 0 {
			state, known = health, true
		}
		if known {
			entry.Status, entry.Error, entry.CheckedAt = state.Status, state.Error, &state.CheckedAt
		}
		out = append(out, entry)
	}
	return out
}

func nodeTargets(services []domain.Service, nodeID uint) []domain.ServiceTarget {
	var out []domain.ServiceTarget
	for _, service := range services {
		for _, target := range service.AllTargets() {
			if target.NodeID != nil && *target.NodeID == nodeID {
				out = append(out, target)
			}
		}
	}
	return out
}
