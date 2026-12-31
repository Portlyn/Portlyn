package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"net/netip"
	"strings"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/networks"
	"portlyn/internal/store"
)

type namedNetworkRequest struct {
	Name      string   `json:"name" validate:"required,max=255"`
	Kind      string   `json:"kind" validate:"required,oneof=addresses node devices"`
	Addresses []string `json:"addresses" validate:"max=500"`
	NodeID    *uint    `json:"node_id" validate:"required_if=Kind node,omitempty,gt=0"`
}

type namedNetworkResponse struct {
	domain.NamedNetwork
	NodeName string `json:"node_name,omitempty"`
	// Current is what the network contains right now. It is empty while the
	// address of a node is not known.
	Current []netip.Prefix `json:"current"`
	// SharedAddress warns that other customers of the provider have the same one.
	SharedAddress bool     `json:"shared_address"`
	UsedBy        []string `json:"used_by"`
}

func (s *Server) handleListNamedNetworks(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.namedNetworks.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]namedNetworkResponse, 0, len(items))
	for _, item := range items {
		response, err := s.namedNetworkResponse(r.Context(), item)
		if err != nil {
			s.internalError(w, err)
			return
		}
		out = append(out, response)
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) namedNetworkResponse(ctx context.Context, item domain.NamedNetwork) (namedNetworkResponse, error) {
	out := namedNetworkResponse{NamedNetwork: item, Current: append([]netip.Prefix{}, s.networks.Prefixes(item.ID)...)}
	used, err := s.namedNetworks.UsedBy(ctx, item.ID)
	if err != nil {
		return out, err
	}
	out.UsedBy = append([]string{}, used...)
	if item.NodeID == nil {
		return out, nil
	}
	if node, err := s.nodes.GetByID(ctx, *item.NodeID); err == nil {
		out.NodeName = node.Name
	}
	seen, err := s.namedNetworks.NodeAddresses(ctx)
	for _, address := range seen {
		if address.NodeID == *item.NodeID && address.Shared {
			out.SharedAddress = true
		}
	}
	return out, err
}

func (s *Server) handleCreateNamedNetwork(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.saveNamedNetwork(w, r, &domain.NamedNetwork{}, "create", stdhttp.StatusCreated)
}

func (s *Server) handleUpdateNamedNetwork(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := s.namedNetworks.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.saveNamedNetwork(w, r, item, "update", stdhttp.StatusOK)
}

func (s *Server) saveNamedNetwork(w stdhttp.ResponseWriter, r *stdhttp.Request, item *domain.NamedNetwork, action string, status int) {
	var req namedNetworkRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item.Name, item.Kind, item.Addresses, item.NodeID = strings.TrimSpace(req.Name), req.Kind, domain.JSONStringSlice{}, nil
	if strings.Trim(item.Name, "0123456789") == "" {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "name needs at least one letter")
		return
	}
	switch item.Kind {
	case domain.NetworkKindAddresses:
		for _, value := range req.Addresses {
			prefix, ok := limits.ParsePrefix(value)
			if !ok {
				writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("%q is not an IP address or CIDR", value))
				return
			}
			item.Addresses = append(item.Addresses, writtenPrefix(prefix))
		}
		if len(item.Addresses) == 0 {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", "addresses must not be empty")
			return
		}
	case domain.NetworkKindNode:
		if _, err := s.nodes.GetByID(r.Context(), *req.NodeID); err != nil {
			s.handleStoreError(w, err)
			return
		}
		item.NodeID = req.NodeID
	}
	if other, err := s.networkByName(r.Context(), item.Name); err == nil && other.ID != item.ID {
		writeError(w, stdhttp.StatusConflict, "name_taken", "there is a network with this name")
		return
	} else if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, err)
		return
	}
	save := s.namedNetworks.Create
	if item.ID != 0 {
		save = s.namedNetworks.Update
	}
	if err := save(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	s.refreshNetworks(r.Context())
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "named_network", &item.ID, item)
	response, err := s.namedNetworkResponse(r.Context(), *item)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, status, response)
}

func (s *Server) handleDeleteNamedNetwork(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := s.namedNetworks.GetByID(r.Context(), id)
	if err == nil {
		err = s.namedNetworks.Delete(r.Context(), id)
	}
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.refreshNetworks(r.Context())
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "named_network", &id, map[string]any{"id": id, "name": item.Name})
	w.WriteHeader(stdhttp.StatusNoContent)
}

func writtenPrefix(prefix netip.Prefix) string {
	if prefix.IsSingleIP() {
		return prefix.Addr().String()
	}
	return prefix.String()
}

func (s *Server) refreshNetworks(ctx context.Context) {
	if err := s.networks.Refresh(context.WithoutCancel(ctx)); err != nil {
		s.logger.Warn("named networks: reading failed", "error", err)
	}
}

// networkByName also finds a network by its number.
func (s *Server) networkByName(ctx context.Context, name string) (domain.NamedNetwork, error) {
	items, err := s.namedNetworks.List(ctx)
	if err != nil {
		return domain.NamedNetwork{}, err
	}
	name = strings.TrimSpace(name)
	id, _ := limits.ParseNetworkRef(limits.NetworkPrefix + name)
	for _, item := range items {
		if item.ID == id || strings.EqualFold(item.Name, name) {
			return item, nil
		}
	}
	return domain.NamedNetwork{}, store.ErrNotFound
}

// resolveNetworks replaces names like network:Home in the lists with the number
// of the network, so that it can be renamed later. Unknown ones are refused.
func (s *Server) resolveNetworks(w stdhttp.ResponseWriter, r *stdhttp.Request, lists ...domain.JSONStringSlice) bool {
	for _, list := range lists {
		for i, value := range list {
			body, negated := strings.CutPrefix(value, "!")
			prefix, name, found := strings.Cut(strings.TrimSpace(body), ":")
			if !found || !strings.EqualFold(prefix+":", limits.NetworkPrefix) {
				continue
			}
			item, err := s.networkByName(r.Context(), name)
			if errors.Is(err, store.ErrNotFound) {
				writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("there is no network %q", strings.TrimSpace(name)))
				return false
			}
			if err != nil {
				s.internalError(w, err)
				return false
			}
			list[i] = limits.NetworkRef(item.ID)
			if negated {
				list[i] = "!" + list[i]
			}
		}
	}
	return true
}

func ruleSourceLists(rules domain.AccessRuleList) []domain.JSONStringSlice {
	out := make([]domain.JSONStringSlice, 0, len(rules))
	for _, rule := range rules {
		out = append(out, rule.Sources)
	}
	return out
}

func serviceAddressLists(item domain.Service) []domain.JSONStringSlice {
	return append(ruleSourceLists(item.AccessRules), item.IPAllowlist, item.IPBlocklist, item.Delivery.Maintenance.Networks)
}

// knownClient returns no address when a proxy that is not trusted names somebody
// else. Strangers may share the address of that proxy.
func (s *Server) knownClient(r *stdhttp.Request) (netip.Addr, bool) {
	forwarded := r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-Ip") != ""
	if r.Header.Get(clientcert.UnknownClientHeader) != "" || forwarded && !s.requestFromTrustedProxy(r) {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(s.clientIPForRequest(r))
	return addr, err == nil
}

// recordNodeAddress is for requests that have proven to come from the node.
func (s *Server) recordNodeAddress(r *stdhttp.Request, nodeID uint) {
	addr, known := s.knownClient(r)
	if !known {
		return
	}
	shared := r.URL.Query().Get("shared_address") == "1"
	if err := networks.Record(r.Context(), s.namedNetworks, nodeID, domain.NodeAddressHeartbeat, addr, shared); err != nil {
		s.logger.Warn("saving the address of a node failed", "node_id", nodeID, "error", err)
	}
}
