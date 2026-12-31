package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	stdhttp "net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/netguard"
	"portlyn/internal/portforward"
	"portlyn/internal/store"
)

type createPortForwardRequest struct {
	Name          string `json:"name" validate:"required,min=2,max=255"`
	Protocol      string `json:"protocol" validate:"required,oneof=tcp udp tcp+udp"`
	ListenPort    int    `json:"listen_port" validate:"required,min=1,max=65535"`
	PortCount     *int   `json:"port_count" validate:"omitempty,min=1,max=100"`
	TargetHost    string `json:"target_host" validate:"required,max=255"`
	TargetPort    *int   `json:"target_port" validate:"omitempty,min=1,max=65535"`
	NodeID        *uint  `json:"node_id" validate:"omitempty,gt=0"`
	ProxyProtocol bool   `json:"proxy_protocol"`
	gameServerFields
	startPageFields
	IPAllowlist      []string `json:"ip_allowlist" validate:"max=500"`
	IPBlocklist      []string `json:"ip_blocklist" validate:"max=500"`
	AllowedCountries []string `json:"allowed_countries" validate:"max=300"`
	BlockedCountries []string `json:"blocked_countries" validate:"max=300"`
	BlockedASNs      []uint   `json:"blocked_asns" validate:"max=500"`
	StaysOpen        bool     `json:"stays_open"`
	Enabled          *bool    `json:"enabled"`
}

type updatePortForwardRequest struct {
	Name          *string `json:"name" validate:"omitempty,min=2,max=255"`
	Protocol      *string `json:"protocol" validate:"omitempty,oneof=tcp udp tcp+udp"`
	ListenPort    *int    `json:"listen_port" validate:"omitempty,min=1,max=65535"`
	PortCount     *int    `json:"port_count" validate:"omitempty,min=1,max=100"`
	TargetHost    *string `json:"target_host" validate:"omitempty,min=1,max=255"`
	TargetPort    *int    `json:"target_port" validate:"omitempty,min=1,max=65535"`
	NodeID        *uint   `json:"node_id" validate:"omitempty,gt=0"`
	ClearNodeID   bool    `json:"clear_node_id"`
	ProxyProtocol *bool   `json:"proxy_protocol"`
	gameServerFields
	startPageFields
	IPAllowlist      *[]string `json:"ip_allowlist" validate:"omitempty,max=500"`
	IPBlocklist      *[]string `json:"ip_blocklist" validate:"omitempty,max=500"`
	AllowedCountries *[]string `json:"allowed_countries" validate:"omitempty,max=300"`
	BlockedCountries *[]string `json:"blocked_countries" validate:"omitempty,max=300"`
	BlockedASNs      *[]uint   `json:"blocked_asns" validate:"omitempty,max=500"`
	StaysOpen        *bool     `json:"stays_open"`
	Enabled          *bool     `json:"enabled"`
}

type portForwardResponse struct {
	domain.PortForward
	NodeName string             `json:"node_name,omitempty"`
	Status   portforward.Status `json:"status"`
	gameView
}

type nodePoll struct {
	supports bool
	ports    map[int]struct{}
}

type nodePolls struct {
	mu    sync.Mutex
	items map[uint]nodePoll
}

func (p *nodePolls) record(id uint, supports bool, sent []tunnelPortForwardItem) {
	ports := make(map[int]struct{}, len(sent))
	for _, item := range sent {
		ports[item.ListenPort] = struct{}{}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.items == nil {
		p.items = make(map[uint]nodePoll)
	}
	p.items[id] = nodePoll{supports: supports, ports: ports}
}

func (p *nodePolls) get(id uint) (nodePoll, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	item, ok := p.items[id]
	return item, ok
}

func (s *Server) SetPortForwards(manager *portforward.Manager) {
	s.portForwarder = manager
	manager.OnTicket(s.takeJoinTicket)
}

func OwnTCPPorts(cfg config.Config) map[int]struct{} {
	ports := make(map[int]struct{})
	for _, addr := range []string{cfg.HTTPAddr, cfg.ProxyHTTPAddr, cfg.ProxyHTTPSAddr} {
		_, raw, err := net.SplitHostPort(strings.TrimSpace(addr))
		if err != nil {
			continue
		}
		if port, err := strconv.Atoi(raw); err == nil && port > 0 {
			ports[port] = struct{}{}
		}
	}
	return ports
}

func (s *Server) handleListPortForwards(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.portForwards.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]portForwardResponse, 0, len(items))
	for _, item := range items {
		out = append(out, s.portForwardResponse(item))
	}
	s.addGameViews(r, out)
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) handleGetPortForward(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	s.writePortForward(w, r, stdhttp.StatusOK, id)
}

func (s *Server) handleCreatePortForward(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createPortForwardRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item := domain.PortForward{
		Name:             strings.TrimSpace(req.Name),
		Protocol:         req.Protocol,
		ListenPort:       req.ListenPort,
		PortCount:        1,
		TargetHost:       normalizeTargetHost(req.TargetHost),
		TargetPort:       req.ListenPort,
		NodeID:           req.NodeID,
		ProxyProtocol:    req.ProxyProtocol,
		IPAllowlist:      normalizeStringList(req.IPAllowlist),
		IPBlocklist:      normalizeStringList(req.IPBlocklist),
		AllowedCountries: normalizeCountryList(req.AllowedCountries),
		BlockedCountries: normalizeCountryList(req.BlockedCountries),
		BlockedASNs:      normalizeASNs(req.BlockedASNs),
		StaysOpen:        req.StaysOpen,
		Enabled:          req.Enabled == nil || *req.Enabled,
	}
	req.applyTo(&item)
	s.showOnStartPage(r, &item, req.startPageFields)
	if req.PortCount != nil {
		item.PortCount = *req.PortCount
	}
	if req.TargetPort != nil {
		item.TargetPort = *req.TargetPort
	}
	if !s.resolveNetworks(w, r, item.IPAllowlist, item.IPBlocklist) || !s.checkPortForward(w, r, item) || !s.checkPlaceRules(w, placeRules{}, portPlaceRules(item)) {
		return
	}
	if err := s.portForwards.Create(r.Context(), &item); err != nil {
		s.portForwardStoreError(w, err)
		return
	}
	s.portForwardChanged(r, "create", item)
	s.writePortForward(w, r, stdhttp.StatusCreated, item.ID)
}

func (s *Server) handleUpdatePortForward(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := s.portForwards.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	var req updatePortForwardRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	before := portPlaceRules(*item)
	applyPortForwardUpdate(item, req)
	s.showOnStartPage(r, item, req.startPageFields)
	if !s.resolveNetworks(w, r, item.IPAllowlist, item.IPBlocklist) || !s.checkPortForward(w, r, *item) || !s.checkPlaceRules(w, before, portPlaceRules(*item)) {
		return
	}
	var keep []string
	if req.JoinRequired == nil {
		// A link created in the meantime has closed the port.
		keep = append(keep, "join_required")
	}
	if err := s.portForwards.Update(r.Context(), item, keep...); err != nil {
		s.portForwardStoreError(w, err)
		return
	}
	s.portForwardChanged(r, "update", *item)
	s.writePortForward(w, r, stdhttp.StatusOK, item.ID)
}

func applyPortForwardUpdate(item *domain.PortForward, req updatePortForwardRequest) {
	req.applyTo(item)
	if req.Name != nil {
		item.Name = strings.TrimSpace(*req.Name)
	}
	if req.Protocol != nil {
		item.Protocol = *req.Protocol
	}
	if req.ListenPort != nil {
		item.ListenPort = *req.ListenPort
	}
	if req.PortCount != nil {
		item.PortCount = *req.PortCount
	}
	if req.TargetHost != nil {
		item.TargetHost = normalizeTargetHost(*req.TargetHost)
	}
	if req.TargetPort != nil {
		item.TargetPort = *req.TargetPort
	}
	if req.ClearNodeID {
		item.NodeID = nil
	} else if req.NodeID != nil {
		item.NodeID = req.NodeID
	}
	if req.ProxyProtocol != nil {
		item.ProxyProtocol = *req.ProxyProtocol
	}
	if req.IPAllowlist != nil {
		item.IPAllowlist = normalizeStringList(*req.IPAllowlist)
	}
	if req.IPBlocklist != nil {
		item.IPBlocklist = normalizeStringList(*req.IPBlocklist)
	}
	if req.AllowedCountries != nil {
		item.AllowedCountries = normalizeCountryList(*req.AllowedCountries)
	}
	if req.BlockedCountries != nil {
		item.BlockedCountries = normalizeCountryList(*req.BlockedCountries)
	}
	if req.BlockedASNs != nil {
		item.BlockedASNs = normalizeASNs(*req.BlockedASNs)
	}
	if req.StaysOpen != nil {
		item.StaysOpen = *req.StaysOpen
	}
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
	}
}

func (s *Server) handleDeletePortForward(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := s.portForwards.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	if err := s.portForwards.Delete(r.Context(), id); err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.portForwardChanged(r, "delete", *item)
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) portForwardChanged(r *stdhttp.Request, action string, item domain.PortForward) {
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "port_forward", &item.ID, map[string]any{
		"name":              item.Name,
		"protocol":          item.Protocol,
		"listen_port":       item.ListenPort,
		"port_count":        item.PortCount,
		"target_host":       item.TargetHost,
		"target_port":       item.TargetPort,
		"node_id":           item.NodeID,
		"enabled":           item.Enabled,
		"ip_allowlist":      item.IPAllowlist,
		"ip_blocklist":      item.IPBlocklist,
		"allowed_countries": item.AllowedCountries,
		"blocked_countries": item.BlockedCountries,
		"blocked_asns":      item.BlockedASNs,
		"stays_open":        item.StaysOpen,
		"game":              item.Game,
		"hostname":          item.Hostname,
		"join_required":     item.JoinRequired,
		"start_page":        item.StartPage,
	})
	s.syncPorts(r.Context())
}

func (s *Server) syncPorts(ctx context.Context) {
	if s.portForwarder == nil {
		return
	}
	if err := s.portForwarder.Sync(context.WithoutCancel(ctx)); err != nil {
		s.logger.Warn("port forwards: sync failed", "error", err)
	}
}

func (s *Server) writePortForward(w stdhttp.ResponseWriter, r *stdhttp.Request, status int, id uint) {
	item, err := s.portForwards.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	out := []portForwardResponse{s.portForwardResponse(*item)}
	s.addGameViews(r, out)
	writeJSON(w, status, out[0])
}

func (s *Server) portForwardResponse(item domain.PortForward) portForwardResponse {
	out := portForwardResponse{PortForward: item, Status: portforward.Status{State: portforward.StateDisabled}}
	if item.Node != nil {
		out.NodeName = item.Node.Name
	}
	if s.portForwarder != nil {
		out.Status = s.portForwarder.Status(item.ID)
	}
	if item.Enabled && s.lockdown.Closes(item.StaysOpen) {
		out.Status.State, out.Status.Error = portforward.StateLockdown, ""
		return out
	}
	if !item.Enabled || item.NodeID == nil {
		return out
	}
	if item.Node == nil {
		out.Status.State, out.Status.Error = portforward.StateError, "node no longer exists"
		return out
	}
	if poll, seen := s.nodePolls.get(item.Node.ID); seen {
		out.Status = poll.explain(out.Status, item.TunnelPort)
	}
	return out
}

// explain puts an old agent first. Without that every visitor would replace the
// hint with a target that does not answer.
func (p nodePoll) explain(status portforward.Status, tunnelPort int) portforward.Status {
	_, sent := p.ports[tunnelPort]
	switch {
	case !p.supports:
		status.State, status.Error = portforward.StateError, "node agent is too old, update it"
	case status.State != portforward.StateError && !sent:
		status.State = portforward.StatePending
	}
	return status
}

func (s *Server) portForwardStoreError(w stdhttp.ResponseWriter, err error) {
	var conflict *store.PortConflictError
	switch {
	case errors.As(err, &conflict):
		writeError(w, stdhttp.StatusConflict, "port_in_use", conflict.Error())
	case errors.Is(err, store.ErrTunnelPortsExhausted):
		writeError(w, stdhttp.StatusConflict, "tunnel_ports_exhausted", err.Error())
	default:
		s.handleStoreError(w, err)
	}
}

func (s *Server) checkPortForward(w stdhttp.ResponseWriter, r *stdhttp.Request, item domain.PortForward) bool {
	if err := validatePortForward(item, OwnTCPPorts(s.cfg)); err != nil {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", err.Error())
		return false
	}
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return false
	}
	if item.Uses(domain.PortProtocolUDP, settings.TunnelListenPort) {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("udp port %d is used by the tunnel", settings.TunnelListenPort))
		return false
	}
	if item.NodeID != nil {
		if _, err := s.nodes.GetByID(r.Context(), *item.NodeID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, stdhttp.StatusBadRequest, "validation_error", "node does not exist")
				return false
			}
			s.internalError(w, err)
			return false
		}
	}
	return true
}

func validatePortForward(item domain.PortForward, own map[int]struct{}) error {
	if item.ListenPort+item.PortCount-1 > 65535 || item.TargetPort+item.PortCount-1 > 65535 {
		return errors.New("port range goes past 65535")
	}
	for port := range own {
		if item.Uses(domain.PortProtocolTCP, port) {
			return fmt.Errorf("tcp port %d is used by Portlyn itself", port)
		}
		if item.NodeID == nil && item.Protocol != domain.PortProtocolUDP && isLoopbackHost(item.TargetHost) &&
			port >= item.TargetPort && port < item.TargetPort+item.PortCount {
			return fmt.Errorf("target port %d is one of Portlyn's own ports", port)
		}
	}
	if item.ProxyProtocol && item.Protocol == domain.PortProtocolUDP {
		return errors.New("proxy_protocol needs tcp")
	}
	if err := errors.Join(validateGameServer(item), validateStartPage(item)); err != nil {
		return err
	}
	if err := validateForwardHost(item.TargetHost); err != nil {
		return err
	}
	for _, list := range [][]string{item.IPAllowlist, item.IPBlocklist} {
		for _, value := range list {
			if !limits.ValidEntry(value) {
				return fmt.Errorf("%q is not an IP address or CIDR", value)
			}
		}
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}

func normalizeTargetHost(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.TrimSuffix(strings.TrimPrefix(value, "["), "]")
}

func validateForwardHost(host string) error {
	if addr, err := netip.ParseAddr(host); err == nil {
		if netguard.IsBlockedAddr(addr) {
			return errors.New("target_host is blocked for security reasons")
		}
		return nil
	}
	if addr, ok := parseLegacyIPv4(host); ok {
		return fmt.Errorf("target_host must be written as %s", addr)
	}
	if netguard.IsBlockedHostName(host) {
		return errors.New("target_host is blocked for security reasons")
	}
	if host == "" || strings.ContainsAny(host, "/:@?# \t%") {
		return errors.New("target_host must be a hostname or IP address without scheme, port or path")
	}
	return nil
}

type tunnelPortForwardItem struct {
	Protocol   string `json:"protocol"`
	ListenPort int    `json:"listen_port"`
	LocalAddr  string `json:"local_addr"`
}

func (s *Server) tunnelPortForwards(ctx context.Context, nodeID uint) ([]tunnelPortForwardItem, error) {
	items, err := s.portForwards.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]tunnelPortForwardItem, 0)
	for _, item := range items {
		if !item.Enabled || item.NodeID == nil || *item.NodeID != nodeID {
			continue
		}
		for _, protocol := range item.Protocols() {
			for offset := range item.PortCount {
				out = append(out, tunnelPortForwardItem{
					Protocol:   protocol,
					ListenPort: item.TunnelPort + offset,
					LocalAddr:  net.JoinHostPort(item.TargetHost, strconv.Itoa(item.TargetPort+offset)),
				})
			}
		}
	}
	return out, nil
}
