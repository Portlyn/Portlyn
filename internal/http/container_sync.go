package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const (
	containerGoneAfter = 10 * time.Minute
	// containerSeenEvery keeps a steady container from writing with every report.
	containerSeenEvery = 2 * time.Minute
	containerSyncLimit = time.Minute
	maxProblem         = 255

	problemLabelsOff  = "Labels are not allowed on this server."
	problemNoLabel    = "The container has no label portlyn.enable any more."
	problemGone       = "The container is gone."
	problemTaken      = "The container is gone and another one has its address now."
	problemNotSaved   = "its service could not be saved"
	problemHostInUse  = "%s is already used by the service %s"
	labelAuditTrigger = "container"
)

// containerSync brings the services of one server in line with its containers.
type containerSync struct {
	s        *Server
	nodeID   uint
	services []domain.Service
	labelled map[string]*domain.ServiceContainer
	wanting  map[string]domain.Container
	problems map[string]string
}

// syncContainers returns what is wrong with labels, by container.
func (s *Server) syncContainers(ctx context.Context, nodeID uint, running []domain.Container) (map[string]string, error) {
	s.routes.Lock()
	defer s.routes.Unlock()
	// A service that is saved but not deployed would stay open, so a report that
	// is cut off is still carried out.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), containerSyncLimit)
	defer cancel()

	links, err := s.containers.store.LinksOn(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	allowed, err := s.containers.store.LabelsAllowed(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	wanting := make(map[string]domain.Container)
	for _, container := range running {
		if allowed && wantsService(container) {
			wanting[container.Name] = container
		}
	}
	if len(links) == 0 && len(wanting) == 0 {
		return nil, nil
	}
	services, err := s.services.List(ctx)
	if err != nil {
		return nil, err
	}
	domains, err := s.domains.List(ctx)
	if err != nil {
		return nil, err
	}
	run := &containerSync{s: s, nodeID: nodeID, services: services, labelled: map[string]*domain.ServiceContainer{}, wanting: wanting, problems: map[string]string{}}

	for i := range links {
		link := &links[i]
		service := run.service(link.ServiceID)
		switch {
		case service == nil:
			err = s.containers.store.Unlink(ctx, link.ID)
		case link.ByLabel:
			run.labelled[link.Name] = link
			if _, ok := wanting[link.Name]; !ok {
				err = run.withoutLabel(ctx, link, service, allowed, running)
			}
		default:
			err = run.follow(ctx, link, service, running)
		}
		if err != nil {
			run.failed(link.Name, err)
		}
	}

	names := make([]string, 0, len(wanting))
	for name := range wanting {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		if err := run.label(ctx, wanting[name], domains); err != nil {
			run.failed(name, err)
		}
	}
	return run.problems, nil
}

// failed keeps the trouble of one container away from the others.
func (c *containerSync) failed(container string, err error) {
	c.problems[container] = problemNotSaved
	c.s.logger.Error("service of a container could not be saved", "node_id", c.nodeID, "container", container, "error", err)
}

func (c *containerSync) service(id uint) *domain.Service {
	index := slices.IndexFunc(c.services, func(item domain.Service) bool { return item.ID == id })
	if index < 0 {
		return nil
	}
	return &c.services[index]
}

func (c *containerSync) onThisServer(service *domain.Service) bool {
	return nodeIDOf(service) == c.nodeID
}

func nodeIDOf(service *domain.Service) uint {
	if service.NodeID == nil {
		return 0
	}
	return *service.NodeID
}

// follow moves a service made by hand to the new address of its container.
func (c *containerSync) follow(ctx context.Context, link *domain.ServiceContainer, service *domain.Service, running []domain.Container) error {
	if service.TargetURL != link.TargetURL || !c.onThisServer(service) || service.Delivery.Redirect != nil {
		return c.s.containers.store.Unlink(ctx, link.ID)
	}
	index := slices.IndexFunc(running, func(item domain.Container) bool { return item.Name == link.Name })
	if index < 0 {
		if addressTaken(link, running) {
			return c.pause(ctx, link, service, problemTaken)
		}
		return nil
	}
	for _, port := range running[index].Ports {
		if port.ContainerPort != link.Port || port.Protocol != domain.PortProtocolTCP {
			continue
		}
		columns := map[string]any{}
		if link.Paused && !service.Enabled {
			columns["enabled"] = true
		}
		settled := len(columns) == 0 && !link.Paused && link.Problem == ""
		target, err := url.Parse(link.TargetURL)
		if err != nil {
			return nil
		}
		if !leadsTo(link.TargetURL, port) {
			target.Host = net.JoinHostPort(port.Host, strconv.Itoa(port.Port))
			columns["target_url"] = target.String()
			if validateServiceTargetURL(target.String()) != nil {
				return nil
			}
		} else if settled {
			return nil
		}
		link.TargetURL, link.Paused, link.Problem, link.SeenAt = target.String(), false, "", time.Now().UTC()
		return c.apply(ctx, link, service, columns)
	}
	return nil
}

// addressTaken tells whether another container got the address that a stopped
// one had. Docker hands them out again right away, and the service would show
// something nobody published. Published ports are chosen on purpose.
func addressTaken(link *domain.ServiceContainer, running []domain.Container) bool {
	return slices.ContainsFunc(running, func(item domain.Container) bool {
		return item.Name != link.Name && slices.ContainsFunc(item.Ports, func(port domain.ContainerPort) bool {
			_, err := netip.ParseAddr(port.Host)
			return err == nil && port.Port == port.ContainerPort && plainHost(port.Host) != "localhost" && leadsTo(link.TargetURL, port)
		})
	})
}

func (c *containerSync) withoutLabel(ctx context.Context, link *domain.ServiceContainer, service *domain.Service, allowed bool, running []domain.Container) error {
	switch {
	case !allowed:
		return c.pause(ctx, link, service, problemLabelsOff)
	case slices.ContainsFunc(running, func(item domain.Container) bool { return item.Name == link.Name }):
		return c.pause(ctx, link, service, problemNoLabel)
	case addressTaken(link, running):
		return c.pause(ctx, link, service, problemTaken)
	case time.Since(link.SeenAt) > containerGoneAfter:
		return c.pause(ctx, link, service, problemGone)
	default:
		return nil
	}
}

func (c *containerSync) pause(ctx context.Context, link *domain.ServiceContainer, service *domain.Service, problem string) error {
	problem = shortProblem(problem)
	if !service.Enabled && link.Problem == problem {
		return nil
	}
	link.Problem = problem
	if !service.Enabled {
		return c.s.containers.store.UpdateService(ctx, link, nil)
	}
	link.Paused = true
	return c.apply(ctx, link, service, map[string]any{"enabled": false})
}

func shortProblem(problem string) string {
	runes := []rune(strings.ReplaceAll(problem, "\x00", ""))
	return string(runes[:min(len(runes), maxProblem)])
}

// label creates or updates the service a container asks for. What is wrong with
// the labels closes the service, because the access they meant is not known.
func (c *containerSync) label(ctx context.Context, container domain.Container, domains []domain.Domain) error {
	wish, err := readContainerLabels(container, domains, normalizeBridgeHost(c.s.cfg.FrontendBaseURL))
	link := c.labelled[container.Name]
	var service *domain.Service
	if link != nil {
		service = c.service(link.ServiceID)
	}
	if err == nil && (link == nil || link.TargetURL != wish.targetURL) {
		err = validateServiceTargetURL(wish.targetURL)
	}
	if err == nil {
		if other := c.holderOf(wish, service); other != nil {
			if abandoned := c.abandoned(other.ID); link == nil && abandoned != nil {
				link, service = abandoned, other
			} else {
				err = fmt.Errorf(problemHostInUse, wish.host, other.Name)
			}
		}
	}
	if err != nil {
		c.problems[container.Name] = err.Error()
		if link == nil || (errors.Is(err, errPortOutOfReach) && time.Since(link.SeenAt) <= containerGoneAfter) {
			return nil
		}
		return c.pause(ctx, link, service, err.Error())
	}
	if link == nil {
		return c.create(ctx, container, wish)
	}

	columns := c.differences(service, link, wish)
	if len(columns) == 0 && link.Name == container.Name && link.Problem == "" && !link.Paused && link.Port == wish.port && slices.Equal(link.Fixed, wish.fixed) {
		if time.Since(link.SeenAt) < containerSeenEvery {
			return nil
		}
		return c.s.containers.store.Seen(ctx, link.ID, time.Now().UTC())
	}
	if link.Paused && !service.Enabled {
		columns["enabled"] = true
	}
	link.Name, link.Port, link.TargetURL, link.Fixed = container.Name, wish.port, wish.targetURL, wish.fixed
	link.Paused, link.Problem, link.SeenAt = false, "", time.Now().UTC()
	return c.apply(ctx, link, service, columns)
}

// holderOf finds a service that already uses the host. Labels never win
// against it, whatever its path is.
func (c *containerSync) holderOf(wish labelledService, own *domain.Service) *domain.Service {
	for i := range c.services {
		if (own == nil || c.services[i].ID != own.ID) && domain.ServiceHost(c.services[i]) == wish.host {
			return &c.services[i]
		}
	}
	return nil
}

// abandoned finds the link of a service made by labels whose container went
// away. A container with a new name and the same host takes it over.
func (c *containerSync) abandoned(serviceID uint) *domain.ServiceContainer {
	for _, link := range c.labelled {
		if _, active := c.wanting[link.Name]; link.ServiceID == serviceID && !active {
			return link
		}
	}
	return nil
}

func labelAccess(access string) map[string]any {
	mode, policy := domain.AccessModeAuthenticated, domain.AuthPolicyAuthenticated
	if access == labelAccessPublic {
		mode, policy = domain.AccessModePublic, domain.AuthPolicyPublic
	}
	return map[string]any{
		"access_mode": mode, "auth_policy": policy, "access_method": domain.AccessMethodSession,
		"access_method_config": domain.JSONObject{}, "use_group_policy": false,
		"allowed_roles": domain.JSONStringSlice{}, "allowed_groups": domain.JSONUintSlice{}, "allowed_service_groups": domain.JSONUintSlice{}, "allowed_users": domain.JSONUintSlice{},
	}
}

func (c *containerSync) differences(service *domain.Service, link *domain.ServiceContainer, wish labelledService) map[string]any {
	columns := map[string]any{}
	if service.DomainID != wish.domainID || service.Subdomain != wish.subdomain || service.Path != "/" {
		columns["domain_id"], columns["subdomain"], columns["path"] = wish.domainID, wish.subdomain, "/"
	}
	if service.TargetURL != wish.targetURL {
		columns["target_url"] = wish.targetURL
	}
	if !c.onThisServer(service) {
		columns["node_id"] = nodeRef(c.nodeID)
	}
	// A label that disappeared gives the choice back, starting with the default.
	decides := func(what string) bool {
		return slices.Contains(wish.fixed, what) || slices.Contains(link.Fixed, what)
	}
	if decides(fixedName) && service.Name != wish.name {
		columns["name"] = wish.name
	}
	access := labelAccess(wish.access)
	if decides(fixedAccess) && (service.AccessMode != access["access_mode"] || service.AccessMethod != domain.AccessMethodSession || len(service.AccessMethodConfig) > 0 || len(service.AllowedUsers) > 0 || service.UseGroupPolicy) {
		for column, value := range access {
			columns[column] = value
		}
	}
	return columns
}

func nodeRef(id uint) *uint {
	if id == 0 {
		return nil
	}
	return &id
}

func (c *containerSync) create(ctx context.Context, container domain.Container, wish labelledService) error {
	service := buildServiceFromCreateRequest(createServiceRequest{
		Name: wish.name, DomainID: wish.domainID, Path: "/", TargetURL: wish.targetURL, TLSMode: "offload",
		AccessMethod: domain.AccessMethodSession, NodeID: nodeRef(c.nodeID),
	}, wish.subdomain, nil)
	access := labelAccess(wish.access)
	service.AccessMode, service.AuthPolicy = access["access_mode"].(string), access["auth_policy"].(string)
	link := &domain.ServiceContainer{
		NodeID: c.nodeID, Name: container.Name, Port: wish.port, TargetURL: wish.targetURL,
		ByLabel: true, Fixed: wish.fixed, SeenAt: time.Now().UTC(),
	}
	if err := c.s.containers.store.CreateService(ctx, service, link); err != nil {
		return err
	}
	return c.deploy(ctx, link, "create", "")
}

func (c *containerSync) apply(ctx context.Context, link *domain.ServiceContainer, service *domain.Service, columns map[string]any) error {
	previousHost := domain.ServiceHost(*service)
	if err := c.s.containers.store.UpdateService(ctx, link, columns); err != nil {
		return err
	}
	if len(columns) == 0 {
		return nil
	}
	return c.deploy(ctx, link, "update", previousHost)
}

func (c *containerSync) deploy(ctx context.Context, link *domain.ServiceContainer, action, previousHost string) error {
	deployed, err := c.s.proxy.ApplyServiceChange(ctx, link.ServiceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	c.s.nodeChanges.request()
	if service := c.service(deployed.ID); service != nil {
		*service = *deployed
	} else {
		c.services = append(c.services, *deployed)
	}
	if host := domain.ServiceHost(*deployed); previousHost != "" && previousHost != host {
		if err := c.s.proxy.InvalidateHost(ctx, previousHost); err != nil {
			return err
		}
	}
	for _, certificate := range c.s.ensureServiceCertificate(ctx, *deployed) {
		_ = c.s.audit.Log(ctx, nil, "auto_create", "certificate", &certificate.ID, map[string]any{
			"certificate_id": certificate.ID, "domain": certificate.PrimaryDomain, "trigger": labelAuditTrigger,
		})
	}
	return c.s.audit.Log(ctx, nil, action, "service", &deployed.ID, map[string]any{
		"trigger": labelAuditTrigger, "container": link.Name, "name": deployed.Name, "host": domain.ServiceHost(*deployed),
		"target_url": deployed.TargetURL, "access_mode": deployed.AccessMode, "enabled": deployed.Enabled, "problem": link.Problem,
	})
}
