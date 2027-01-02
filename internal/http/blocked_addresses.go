package http

import (
	"context"
	stdhttp "net/http"
	"net/netip"
	"slices"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/setup"
)

const maxPortBlocklist = 500

// blockLists are the lists of all domains and ports. An address counts as
// blocked when it is in every one of them.
type blockLists struct {
	domains []domain.Domain
	ports   []domain.PortForward
	// named returns the addresses of a named network.
	named func(id uint) []netip.Prefix
}

func (s *Server) blockLists(ctx context.Context) (blockLists, error) {
	domains, err := s.domains.List(ctx)
	if err != nil {
		return blockLists{}, err
	}
	ports, err := s.portForwards.List(ctx)
	return blockLists{domains, ports, s.networks.Prefixes}, err
}

func (l blockLists) contain(address string) bool {
	network, ok := limits.ParsePrefix(address)
	if !ok || len(l.domains)+len(l.ports) == 0 {
		return false
	}
	return !slices.ContainsFunc(l.domains, func(item domain.Domain) bool { return !l.covers(item.IPBlocklist, network) }) &&
		!slices.ContainsFunc(l.ports, func(item domain.PortForward) bool { return !l.covers(item.IPBlocklist, network) })
}

func (l blockLists) covers(list []string, network netip.Prefix) bool {
	rules := limits.ParseLists(nil, list)
	wider := func(other netip.Prefix) bool { return other.Bits() <= network.Bits() && other.Contains(network.Addr()) }
	return slices.ContainsFunc(rules.Block, wider) ||
		slices.ContainsFunc(rules.BlockNamed, func(id uint) bool { return slices.ContainsFunc(l.named(id), wider) })
}

type blockAddressRequest struct {
	Address string `json:"address" validate:"required,max=64"`
	// Own is the consent to block an address of the own network.
	Own bool `json:"own"`
}

func (s *Server) handleBlockAddress(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req blockAddressRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	network, ok := s.blockableNetwork(w, r, req.Address)
	if !ok {
		return
	}
	if !req.Own && !s.belongsToNobody(w, r, network) {
		return
	}
	s.changeBlockLists(w, r, "block_address", network, func(lists blockLists, list domain.JSONStringSlice) domain.JSONStringSlice {
		if lists.covers(list, network) {
			return list
		}
		return append(slices.Clone(list), networkText(network))
	})
}

func (s *Server) handleUnblockAddress(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	network, ok := limits.ParsePrefix(r.URL.Query().Get("address"))
	if !ok {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "address is not an IP address or network")
		return
	}
	s.changeBlockLists(w, r, "unblock_address", network, func(_ blockLists, list domain.JSONStringSlice) domain.JSONStringSlice {
		return slices.DeleteFunc(slices.Clone(list), func(item string) bool {
			other, ok := limits.ParsePrefix(item)
			return ok && other == network
		})
	})
}

func (s *Server) belongsToNobody(w stdhttp.ResponseWriter, r *stdhttp.Request, network netip.Prefix) bool {
	lists, err := s.blockLists(r.Context())
	owner := ""
	if err == nil {
		owner, err = s.ownerOf(r.Context(), network, lists)
	}
	if err != nil {
		s.internalError(w, err)
		return false
	}
	if owner != "" {
		writeError(w, stdhttp.StatusConflict, "own_network", networkText(network)+" belongs to "+owner)
	}
	return owner == ""
}

// blockableNetwork refuses what would lock out the admin or everybody.
func (s *Server) blockableNetwork(w stdhttp.ResponseWriter, r *stdhttp.Request, raw string) (netip.Prefix, bool) {
	network, ok := limits.ParsePrefix(raw)
	if !ok || network.Addr().Is4In6() || network.Addr().IsUnspecified() || network.Addr().IsLoopback() || network.Addr().Is4() && network.Bits() < 24 || network.Addr().Is6() && network.Bits() < 48 {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "address is not a single IP address or a small network")
		return network, false
	}
	if own, err := netip.ParseAddr(s.clientIPForRequest(r)); err == nil && network.Contains(own.Unmap().WithZone("")) {
		writeError(w, stdhttp.StatusConflict, "own_address", "this is your own address")
		return network, false
	}
	proxies := limits.ParseLists(nil, s.cfg.TrustedProxyCIDRs).Block
	if s.proxy != nil {
		for _, finding := range s.proxy.ForwarderReport().Findings {
			proxies = append(proxies, limits.ParseLists(nil, []string{finding.Prefix}).Block...)
		}
	}
	if slices.ContainsFunc(proxies, network.Overlaps) {
		writeError(w, stdhttp.StatusConflict, "proxy_address", "this is the address of a proxy that many visitors come through")
		return network, false
	}
	inTunnel, err := s.tunnelNetwork(r.Context())
	if err != nil {
		s.internalError(w, err)
		return network, false
	}
	if inTunnel.IsValid() && network.Overlaps(inTunnel) {
		writeError(w, stdhttp.StatusConflict, "tunnel_address", "this address belongs to the tunnel and may go to another device later")
		return network, false
	}
	return network, true
}

// tunnelNetwork is invalid while the tunnel is off.
func (s *Server) tunnelNetwork(ctx context.Context) (netip.Prefix, error) {
	settings, err := s.appSettings.Get(ctx)
	if err != nil || !settings.TunnelEnabled {
		return netip.Prefix{}, err
	}
	network, _ := limits.ParsePrefix(settings.TunnelCIDR)
	return network, nil
}

func networkText(network netip.Prefix) string {
	if network.IsSingleIP() {
		return network.Addr().String()
	}
	return network.String()
}

func (s *Server) changeBlockLists(w stdhttp.ResponseWriter, r *stdhttp.Request, action string, network netip.Prefix, with func(blockLists, domain.JSONStringSlice) domain.JSONStringSlice) {
	s.blocking.Lock()
	defer s.blocking.Unlock()
	lists, err := s.blockLists(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if len(lists.domains)+len(lists.ports) == 0 {
		writeError(w, stdhttp.StatusConflict, "nothing_to_protect", "there is no domain or port yet")
		return
	}
	change := func(list domain.JSONStringSlice) domain.JSONStringSlice { return with(lists, list) }
	for i := range lists.ports {
		if len(change(lists.ports[i].IPBlocklist)) > maxPortBlocklist {
			writeError(w, stdhttp.StatusConflict, "list_full", "the blocked networks of "+lists.ports[i].Name+" are full")
			return
		}
	}
	if s.blockListLocked(w, r, lists, change) {
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "network_settings", nil, map[string]any{"name": networkText(network)})
	for i := range lists.domains {
		if err := s.changeDomainBlockList(r.Context(), &lists.domains[i], change); err != nil {
			s.internalError(w, err)
			return
		}
	}
	for i := range lists.ports {
		item := &lists.ports[i]
		next := change(item.IPBlocklist)
		if len(next) == len(item.IPBlocklist) {
			continue
		}
		item.IPBlocklist = next
		if err := s.portForwards.Update(r.Context(), item); err != nil {
			s.internalError(w, err)
			return
		}
	}
	if s.portForwarder != nil {
		if err := s.portForwarder.Sync(context.WithoutCancel(r.Context())); err != nil {
			s.logger.Warn("port forwards: sync failed", "error", err)
		}
	}
	if action == "unblock_address" && lists.contain(networkText(network)) {
		writeError(w, stdhttp.StatusConflict, "still_blocked", "a larger blocked network or a named one contains this address")
		return
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"address": networkText(network), "blocked": lists.contain(networkText(network))})
}

// blockListLocked refuses when the setup file would bring a list back later.
func (s *Server) blockListLocked(w stdhttp.ResponseWriter, r *stdhttp.Request, lists blockLists, change func(domain.JSONStringSlice) domain.JSONStringSlice) bool {
	marks, err := s.setupMarks().List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return true
	}
	locked := func(section string, id uint, name string, list domain.JSONStringSlice) bool {
		at := slices.IndexFunc(marks, func(mark domain.SetupFileEntry) bool { return mark.Section == section && mark.TargetID == id })
		if at < 0 || len(change(list)) == len(list) {
			return false
		}
		writeSetupLock(w, name+" comes", marks[at].File)
		return true
	}
	return slices.ContainsFunc(lists.domains, func(item domain.Domain) bool {
		return locked(setup.Domains, item.ID, item.Name, item.IPBlocklist)
	}) || slices.ContainsFunc(lists.ports, func(item domain.PortForward) bool {
		return locked(setup.Ports, item.ID, item.Name, item.IPBlocklist)
	})
}

func (s *Server) changeDomainBlockList(ctx context.Context, item *domain.Domain, change func(domain.JSONStringSlice) domain.JSONStringSlice) error {
	next := change(item.IPBlocklist)
	if len(next) == len(item.IPBlocklist) {
		return nil
	}
	services, err := s.services.ListByDomainID(ctx, item.ID)
	if err != nil {
		return err
	}
	item.IPBlocklist = next
	if err := s.domains.Update(ctx, item); err != nil {
		return err
	}
	return s.invalidateServiceHostsForDomain(ctx, item.Name, item.Name, services)
}
