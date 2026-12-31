package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"portlyn/internal/dockerscan"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const (
	containerReportFresh = 3 * time.Minute
	containerLeaseName   = "portlyn:containers"
	containerLease       = 90 * time.Second
)

// containerBook keeps the latest report of every server in memory.
type containerBook struct {
	store *store.ContainerStore
	owner string
	// sync lets one report at a time change services.
	sync sync.Mutex

	mu      sync.Mutex
	servers map[uint]containerServer
	// outdated are nodes that do not know their latest targets yet. Their next
	// report tells them, which is sooner than they would ask.
	outdated map[uint]bool
}

type containerServer struct {
	containers []domain.Container
	problems   map[string]string
	failure    string
	reportedAt time.Time
}

func newContainerBook(containers *store.ContainerStore) *containerBook {
	return &containerBook{store: containers, owner: fmt.Sprintf("hub-%d", time.Now().UnixNano()), servers: map[uint]containerServer{}, outdated: map[uint]bool{}}
}

func (b *containerBook) get(nodeID uint) (containerServer, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	server, ok := b.servers[nodeID]
	return server, ok && time.Since(server.reportedAt) < containerReportFresh
}

func (b *containerBook) put(nodeID uint, server containerServer) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.servers[nodeID] = server
}

func (b *containerBook) setOutdated(nodeID uint) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.outdated[nodeID] = true
}

func (b *containerBook) takeOutdated(nodeID uint) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	outdated := b.outdated[nodeID]
	delete(b.outdated, nodeID)
	return outdated
}

// StartContainers watches the containers on the machine of the hub. With
// several hubs only one of them applies labels.
func (s *Server) StartContainers(ctx context.Context) {
	go dockerscan.Watch(ctx, func(report domain.ContainerReport) bool {
		leads, err := s.leadsContainers(ctx)
		if err == nil {
			err = s.takeContainers(ctx, 0, report, leads)
		}
		if err != nil && ctx.Err() == nil {
			s.logger.Warn("containers of this server could not be processed", "error", err)
		}
		return err == nil
	})
}

func (s *Server) leadsContainers(ctx context.Context) (bool, error) {
	if s.monitoring == nil {
		return true, nil
	}
	return s.monitoring.Lead(ctx, containerLeaseName, s.containers.owner, containerLease)
}

func (s *Server) takeContainers(ctx context.Context, nodeID uint, report domain.ContainerReport, apply bool) error {
	server, _ := s.containers.get(nodeID)
	server.reportedAt, server.failure = time.Now().UTC(), report.Error
	if report.Error != "" {
		s.containers.put(nodeID, server)
		return nil
	}
	server.containers = slices.DeleteFunc(report.Containers, func(item domain.Container) bool {
		return s.validate.Struct(item) != nil || slices.ContainsFunc(item.Ports, func(port domain.ContainerPort) bool { return !validContainerHost(port.Host) })
	})
	s.containers.put(nodeID, server)
	if !apply {
		return nil
	}
	return s.applyContainers(ctx, nodeID, server)
}

func (s *Server) applyContainers(ctx context.Context, nodeID uint, server containerServer) error {
	problems, changed, err := s.syncContainers(ctx, nodeID, server.containers)
	if err == nil {
		server.problems = problems
		s.containers.put(nodeID, server)
	}
	if changed {
		s.containers.setOutdated(nodeID)
	}
	return err
}

func (s *Server) handleReportContainers(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if !s.requireNodeSecureTransport(w, r) {
		return
	}
	node, ok := s.loadNode(w, r)
	if !ok {
		return
	}
	if !s.authorizeNodeHeartbeat(r, node) {
		if !s.enforceNodeRateLimit(w, r, "node_heartbeat_auth_fail", s.cfg.NodeHeartbeatAuthFailRateLimit, s.cfg.NodeHeartbeatAuthFailRateWindow) {
			return
		}
		writeError(w, stdhttp.StatusUnauthorized, "unauthorized", "missing or invalid node token")
		return
	}
	if !s.enforceNodeRateLimit(w, r, fmt.Sprintf("node_containers:%d", node.ID), nodeHeartbeatRateLimit, nodeHeartbeatRateWindow) {
		return
	}
	var report domain.ContainerReport
	if !s.decodeAndValidate(w, r, &report) {
		return
	}
	if err := s.takeContainers(r.Context(), node.ID, report, true); err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"targets_changed": s.containers.takeOutdated(node.ID)})
}

type containerResponse struct {
	domain.Container
	NodeID       *uint  `json:"node_id"`
	Hidden       bool   `json:"hidden"`
	WantsService bool   `json:"wants_service"`
	ServiceID    *uint  `json:"service_id"`
	Problem      string `json:"problem"`
}

type containerServerResponse struct {
	NodeID        *uint     `json:"node_id"`
	LabelsAllowed bool      `json:"labels_allowed"`
	Error         string    `json:"error"`
	ReportedAt    time.Time `json:"reported_at"`
}

type containerServiceResponse struct {
	ServiceID uint     `json:"service_id"`
	NodeID    *uint    `json:"node_id"`
	Container string   `json:"container"`
	ByLabel   bool     `json:"by_label"`
	Fixed     []string `json:"fixed"`
	Paused    bool     `json:"paused"`
	Problem   string   `json:"problem"`
}

type containersResponse struct {
	Servers    []containerServerResponse  `json:"servers"`
	Containers []containerResponse        `json:"containers"`
	Services   []containerServiceResponse `json:"services"`
}

func (s *Server) handleListContainers(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	response, err := s.listContainers(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) listContainers(ctx context.Context) (containersResponse, error) {
	out := containersResponse{Servers: []containerServerResponse{}, Containers: []containerResponse{}, Services: []containerServiceResponse{}}
	hosts, err := s.containers.store.Hosts(ctx)
	if err != nil {
		return out, err
	}
	links, err := s.containers.store.Links(ctx)
	if err != nil {
		return out, err
	}
	services, err := s.services.List(ctx)
	if err != nil {
		return out, err
	}
	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return out, err
	}
	for _, link := range links {
		out.Services = append(out.Services, containerServiceResponse{
			ServiceID: link.ServiceID, NodeID: nodeRef(link.NodeID), Container: link.Name, ByLabel: link.ByLabel,
			Fixed: append([]string{}, link.Fixed...), Paused: link.Paused, Problem: link.Problem,
		})
	}
	ids := []uint{0}
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}
	for _, id := range ids {
		server, ok := s.containers.get(id)
		if !ok {
			continue
		}
		var host domain.ContainerHost
		if index := slices.IndexFunc(hosts, func(item domain.ContainerHost) bool { return item.NodeID == id }); index >= 0 {
			host = hosts[index]
		}
		out.Servers = append(out.Servers, containerServerResponse{NodeID: nodeRef(id), LabelsAllowed: host.LabelsAllowed, Error: server.failure, ReportedAt: server.reportedAt})
		for _, item := range server.containers {
			out.Containers = append(out.Containers, containerResponse{
				Container: item, NodeID: nodeRef(id),
				Hidden:       slices.Contains(host.Hidden, item.Name) || strings.EqualFold(item.Labels["hide"], "true"),
				WantsService: wantsService(item),
				ServiceID:    serviceOfContainer(id, item, links, services),
				Problem:      server.problems[item.Name],
			})
		}
	}
	return out, nil
}

func serviceOfContainer(nodeID uint, container domain.Container, links []domain.ServiceContainer, services []domain.Service) *uint {
	for _, link := range links {
		if link.NodeID == nodeID && link.Name == container.Name {
			return &link.ServiceID
		}
	}
	for i := range services {
		if nodeIDOf(&services[i]) != nodeID {
			continue
		}
		if slices.ContainsFunc(container.Ports, func(port domain.ContainerPort) bool { return leadsTo(services[i].TargetURL, port) }) {
			return &services[i].ID
		}
	}
	return nil
}

type hideContainerRequest struct {
	NodeID *uint  `json:"node_id"`
	Name   string `json:"name" validate:"required,max=255"`
	Hidden bool   `json:"hidden"`
}

func (s *Server) handleHideContainer(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req hideContainerRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	nodeID, ok := s.containerServerID(w, r, req.NodeID)
	if !ok {
		return
	}
	if err := s.containers.store.Hide(r.Context(), nodeID, req.Name, req.Hidden); err != nil {
		s.internalError(w, err)
		return
	}
	s.handleListContainers(w, r)
}

type containerLabelsRequest struct {
	NodeID  *uint `json:"node_id"`
	Allowed bool  `json:"allowed"`
}

func (s *Server) handleAllowContainerLabels(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req containerLabelsRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	nodeID, ok := s.containerServerID(w, r, req.NodeID)
	if !ok {
		return
	}
	if err := s.containers.store.AllowLabels(r.Context(), nodeID, req.Allowed); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "container_labels", "node", req.NodeID, map[string]any{"allowed": req.Allowed})
	server, known := s.containers.get(nodeID)
	if !known {
		server = containerServer{}
	}
	apply := !req.Allowed || (known && server.failure == "")
	if apply && nodeID == 0 && req.Allowed {
		leads, err := s.leadsContainers(r.Context())
		if err != nil {
			s.internalError(w, err)
			return
		}
		apply = leads
	}
	if apply {
		if err := s.applyContainers(r.Context(), nodeID, server); err != nil {
			s.internalError(w, err)
			return
		}
	}
	s.handleListContainers(w, r)
}

func (s *Server) containerServerID(w stdhttp.ResponseWriter, r *stdhttp.Request, nodeID *uint) (uint, bool) {
	if nodeID == nil {
		return 0, true
	}
	node, err := s.nodes.GetByID(r.Context(), *nodeID)
	if err != nil {
		s.handleStoreError(w, err)
		return 0, false
	}
	return node.ID, true
}

type serviceContainerRequest struct {
	Name string `json:"name" validate:"required,max=255"`
	Port int    `json:"port" validate:"min=1,max=65535"`
}

// linkContainer lets a service follow the address of the container it was made from.
func (s *Server) linkContainer(ctx context.Context, item *domain.Service, req *serviceContainerRequest) error {
	if req == nil {
		return nil
	}
	s.containers.setOutdated(nodeIDOf(item))
	return s.containers.store.SetLink(ctx, &domain.ServiceContainer{
		ServiceID: item.ID, NodeID: nodeIDOf(item), Name: req.Name, Port: req.Port, TargetURL: item.TargetURL, SeenAt: time.Now().UTC(),
	})
}

func (s *Server) labelLink(ctx context.Context, serviceID uint) (*domain.ServiceContainer, error) {
	link, err := s.containers.store.LinkOf(ctx, serviceID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !link.ByLabel) {
		return nil, nil
	}
	return link, err
}

// refuseLabelled answers the request when it would change what labels decide.
func (s *Server) refuseLabelled(w stdhttp.ResponseWriter, r *stdhttp.Request, item *domain.Service, req updateServiceRequest) bool {
	link, err := s.labelLink(r.Context(), item.ID)
	if err != nil {
		s.internalError(w, err)
		return true
	}
	if link == nil {
		return false
	}
	moved := func(value *uint, current uint) bool { return value != nil && *value != current }
	other := func(value *string, current string) bool { return value != nil && strings.TrimSpace(*value) != current }
	changes := moved(req.DomainID, item.DomainID) || other(req.Subdomain, item.Subdomain) || other(req.Path, item.Path) ||
		other(req.TargetURL, item.TargetURL) || moved(req.NodeID, nodeIDOf(item)) || req.Node != nil ||
		(req.ClearNodeID != nil && *req.ClearNodeID && item.NodeID != nil)
	if slices.Contains(link.Fixed, fixedName) {
		changes = changes || other(req.Name, item.Name)
	}
	if slices.Contains(link.Fixed, fixedAccess) {
		changes = changes || req.AccessPolicy != nil || req.AuthPolicy != nil || req.UseGroupPolicy != nil || req.AccessMethod != nil || req.AccessMethodConfig != nil
	}
	if changes {
		writeError(w, stdhttp.StatusConflict, "set_by_label", fmt.Sprintf("the labels of the container %s decide this", link.Name))
	}
	return changes
}

// refuseLabelledDelete keeps a service that its container would only bring back.
func (s *Server) refuseLabelledDelete(w stdhttp.ResponseWriter, r *stdhttp.Request, id uint) bool {
	link, err := s.labelLink(r.Context(), id)
	if err != nil {
		s.internalError(w, err)
		return true
	}
	if link == nil || link.Problem != "" || time.Since(link.SeenAt) > 2*containerSeenEvery {
		return false
	}
	writeError(w, stdhttp.StatusConflict, "set_by_label", fmt.Sprintf("the container %s still asks for this service, remove its label portlyn.enable first", link.Name))
	return true
}
