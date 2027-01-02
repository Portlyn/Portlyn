package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	stdhttp "net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/wake"
)

const (
	wakePause       = time.Minute
	nodeOrderBudget = 5 * time.Second
)

var (
	errWokenJustNow = errors.New("a packet was sent less than a minute ago")
	errNodeTooOld   = errors.New("node agent is too old to wake machines, update it")
	errNodeAway     = errors.New("node does not answer")
)

// wakeTarget has the packet sent by whoever is next to the machine: its node, or
// if that is asleep as well, this hub and every other node.
func (s *Server) wakeTarget(ctx context.Context, target domain.ServiceTarget) (wake.Answer, error) {
	claimed, err := s.services.ClaimWake(ctx, target.ID, time.Now().UTC(), wakePause)
	if err != nil {
		return wake.Answer{}, err
	}
	if !claimed {
		return wake.Answer{}, errWokenJustNow
	}
	order := wake.Order{MAC: target.MAC, Host: target.Host()}
	var (
		failure error
		sent    bool
	)
	own := isLoopbackHost(order.Host)
	if target.Node != nil && !own {
		answer, err := s.askNode(ctx, *target.Node, "/wake", order)
		if err == nil && answer.SameNetwork {
			return answer, nil
		}
		failure, sent = err, err == nil
	}
	answer, err := s.wakeFromEverywhere(ctx, target.NodeID, order)
	// Which network a machine is in that only knows itself as 127.0.0.1 is open.
	if err == nil && (answer.SameNetwork || own) {
		return wake.Answer{MAC: order.MAC, SameNetwork: true}, nil
	}
	if err != nil && !sent {
		return answer, errors.Join(failure, err, s.services.ForgetWake(ctx, target.ID))
	}
	return answer, errors.Join(failure, s.services.MissedWake(ctx, target.ID))
}

func (s *Server) wakeFromEverywhere(ctx context.Context, except *uint, order wake.Order) (wake.Answer, error) {
	best, err := s.sendWake(ctx, order)
	nodes, listErr := s.nodes.List(ctx)
	if listErr != nil {
		return best, err
	}
	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	view := s.tunnelView(ctx)
	for _, node := range nodes {
		s.evaluateNodeStatus(&node, view)
		if node.Status != domain.NodeStatusOnline || (except != nil && *except == node.ID) {
			continue
		}
		wg.Go(func() {
			answer, askErr := s.askNode(ctx, node, "/wake", order)
			if askErr != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil || answer.SameNetwork {
				best, err = answer, nil
			}
		})
	}
	wg.Wait()
	return best, err
}

func (s *Server) sendWake(ctx context.Context, order wake.Order) (wake.Answer, error) {
	if s.wakeSender != nil {
		return s.wakeSender(ctx, order)
	}
	return wake.Send(ctx, order)
}

// askNode talks to the agent through its tunnel, which nobody but the hub can do.
func (s *Server) askNode(ctx context.Context, node domain.Node, path string, order wake.Order) (wake.Answer, error) {
	if s.tunnel == nil || strings.TrimSpace(node.WGTunnelIP) == "" {
		return wake.Answer{}, errNodeAway
	}
	tunnel := s.tunnel.Server()
	if tunnel == nil || !tunnel.Started() {
		return wake.Answer{}, errNodeAway
	}
	return askNodeOver(ctx, tunnel.DialContext, node, path, order)
}

func askNodeOver(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), node domain.Node, path string, order wake.Order) (wake.Answer, error) {
	ctx, cancel := context.WithTimeout(ctx, nodeOrderBudget)
	defer cancel()
	body, err := json.Marshal(order)
	if err != nil {
		return wake.Answer{}, err
	}
	address := net.JoinHostPort(strings.TrimSpace(node.WGTunnelIP), strconv.Itoa(domain.NodeWakePort))
	req, err := stdhttp.NewRequestWithContext(ctx, stdhttp.MethodPost, "http://"+address+path, bytes.NewReader(body))
	if err != nil {
		return wake.Answer{}, err
	}
	client := &stdhttp.Client{
		Transport: &stdhttp.Transport{DialContext: dial, DisableKeepAlives: true},
		// A node must not send the hub on to other nodes, which trust it.
		CheckRedirect: func(*stdhttp.Request, []*stdhttp.Request) error { return stdhttp.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		if strings.Contains(err.Error(), "refused") {
			return wake.Answer{}, errNodeTooOld
		}
		return wake.Answer{}, errNodeAway
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return wake.Answer{}, errNodeAway
	}
	if resp.StatusCode != stdhttp.StatusOK {
		return wake.Answer{}, fmt.Errorf("node: %s", strings.TrimSpace(string(data)))
	}
	var answer wake.Answer
	return answer, json.Unmarshal(data, &answer)
}

// wakeForVisitor is called by the proxy for somebody who may open the service.
func (s *Server) wakeForVisitor(ctx context.Context, service domain.Service, target domain.ServiceTarget) error {
	_, err := s.wakeTarget(ctx, target)
	if errors.Is(err, errWokenJustNow) {
		return nil
	}
	if err == nil {
		_ = s.audit.Log(ctx, nil, "wake", "service", &service.ID, map[string]any{"service_name": service.Name, "target": target.Address()})
	}
	return err
}

func (s *Server) handleWakeTarget(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadService(w, r)
	if !ok {
		return
	}
	id, ok := s.parseIDParam(w, r, "targetId")
	if !ok {
		return
	}
	var target *domain.ServiceTarget
	for _, candidate := range item.AllTargets() {
		if candidate.ID == id && id != 0 {
			target = &candidate
		}
	}
	if target == nil {
		writeError(w, stdhttp.StatusNotFound, "not_found", "resource not found")
		return
	}
	if target.MAC == "" {
		writeError(w, stdhttp.StatusConflict, "no_mac_address", "the target has no MAC address")
		return
	}
	answer, err := s.wakeTarget(r.Context(), *target)
	if err != nil {
		s.writeWakeError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "wake", "service", &item.ID, map[string]any{"service_name": item.Name, "target": target.Address()})
	writeJSON(w, stdhttp.StatusOK, answer)
}

func (s *Server) writeWakeError(w stdhttp.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errWokenJustNow):
		w.Header().Set("Retry-After", strconv.Itoa(int(wakePause.Seconds())))
		writeError(w, stdhttp.StatusTooManyRequests, "woken_just_now", err.Error())
	case errors.Is(err, errNodeTooOld):
		writeError(w, stdhttp.StatusConflict, "node_too_old", err.Error())
	case errors.Is(err, errNodeAway):
		writeError(w, stdhttp.StatusBadGateway, "node_away", err.Error())
	default:
		writeError(w, stdhttp.StatusBadGateway, "wake_failed", err.Error())
	}
}

// handleFindMAC offers what the node or this hub knows about a machine nearby.
func (s *Server) handleFindMAC(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	host := normalizeTargetHost(r.URL.Query().Get("host"))
	if err := validateForwardHost(host); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return
	}
	raw := r.URL.Query().Get("node_id")
	if raw == "" {
		answer := wake.Answer{}
		if !isLoopbackHost(host) {
			answer = wake.Find(r.Context(), host)
		}
		writeJSON(w, stdhttp.StatusOK, answer)
		return
	}
	id, err := strconv.ParseUint(raw, 10, strconv.IntSize)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "invalid_id", "node_id must be a positive integer")
		return
	}
	node, err := s.nodes.GetByID(r.Context(), uint(id))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "node does not exist")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	answer, err := s.askNode(r.Context(), *node, "/find", wake.Order{Host: host})
	if err != nil {
		s.writeWakeError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, answer)
}
