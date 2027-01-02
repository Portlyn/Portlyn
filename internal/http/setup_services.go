package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	stdhttp "net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
	"portlyn/internal/store"
)

var errSetByLabels = errors.New("the labels of its container decide this")

func tidyPort(fields map[string]any) error {
	if fields["target_port"] == nil {
		fields["target_port"] = fields["listen_port"]
	}
	return nil
}

// tidyAuthority names an authority after its certificate, like the hub does.
func tidyAuthority(fields map[string]any) error {
	authority, err := clientcert.ParseAuthority(textOf(fields["certificate_pem"]), "", time.Now())
	if err != nil {
		return err
	}
	fields["name"], fields["certificate_pem"] = authority.Name, authority.CertificatePEM
	return nil
}

func tidyService(fields map[string]any) error {
	if delivery, ok := fields["delivery"].(map[string]any); ok {
		if redirect, ok := delivery["redirect"].(map[string]any); ok {
			delivery, redirect = maps.Clone(delivery), maps.Clone(redirect)
			if _, given := redirect["on"]; !given {
				redirect["on"] = true
			}
			delivery["redirect"], fields["delivery"] = redirect, delivery
		}
	}
	if fields["targets"] == nil {
		return nil
	}
	if fields["target_url"] != nil || fields["node"] != nil {
		return errors.New("has targets, so target_url and node belong into them")
	}
	targets, ok := fields["targets"].([]any)
	if !ok || len(targets) == 0 {
		return errors.New("targets must be a list of targets")
	}
	for _, item := range targets {
		if _, ok := item.(map[string]any); !ok {
			return errors.New("targets must be a list of targets")
		}
	}
	if first := targets[0].(map[string]any); len(targets) == 1 && isEmptyValue(first["mac"]) {
		for name := range first {
			if name != "url" && name != "node" && name != "mac" {
				return fmt.Errorf("unknown field %q", name)
			}
		}
		fields["target_url"], fields["node"] = first["url"], first["node"]
		delete(fields, "targets")
	}
	return nil
}

// addServiceFields reads what a service has beyond its own fields.
func (s *Server) addServiceFields(fields map[string]any, item domain.Service, link *domain.ServiceContainer, nodes map[uint]string) {
	if targets := item.AllTargets(); len(targets) > 1 || (len(item.Targets) == 1 && targets[0].MAC != "") {
		list := make([]any, 0, len(targets))
		for _, target := range targets {
			list = append(list, map[string]any{"url": target.URL, "node": nameOf(target.NodeID, nodes), "mac": target.MAC})
		}
		delete(fields, "target_url")
		delete(fields, "node")
		fields["targets"] = list
	} else {
		fields["node"] = nameOf(item.NodeID, nodes)
		delete(fields, "targets")
	}
	delivery := fields["delivery"].(map[string]any)
	if redirect, ok := delivery["redirect"].(map[string]any); ok {
		redirect["on"] = true
	}
	for i, rule := range delivery["request_headers"].([]any) {
		header := rule.(map[string]any)
		if header["hidden"] == true {
			header["value"] = plainSecret(item.Delivery.RequestHeaders[i].Value)
		}
		delete(header, "hidden")
	}
	if link == nil || link.ByLabel {
		return
	}
	// A pause because of the container is over when it is back.
	fields["enabled"] = item.Enabled || link.Paused
	if link.TargetURL == item.TargetURL && nodeIDOf(&item) == link.NodeID && item.Delivery.Redirect == nil {
		fields["container"] = map[string]any{"name": link.Name, "port": float64(link.Port)}
	}
}

func firstTarget(fields map[string]any) (address, node string) {
	if targets, ok := fields["targets"].([]any); ok && len(targets) > 0 {
		first, _ := targets[0].(map[string]any)
		return textOf(first["url"]), textOf(first["node"])
	}
	return textOf(fields["target_url"]), textOf(fields["node"])
}

// followContainer leaves the address to the container when the file names the
// same one or none. An empty container in the file ends that.
func (r *setupRun) followContainer(name string, wanted, have map[string]any) {
	container, _ := have["container"].(map[string]any)
	_, given := wanted["container"]
	if container == nil || (given && !sameValue(wanted["container"], container)) {
		return
	}
	address, node := firstTarget(wanted)
	current, sameNode := firstTarget(have)
	to, err := url.Parse(address)
	at, atErr := url.Parse(current)
	if err != nil || atErr != nil || address == "" || node != sameNode {
		return
	}
	if !given && to.Host != at.Host {
		r.note(fmt.Sprintf("service %s: the address follows the container %s", name, container["name"]))
	}
	to.Host = at.Host
	wanted["container"] = container
	if targets, ok := wanted["targets"].([]any); ok {
		targets = append([]any{}, targets...)
		first := maps.Clone(targets[0].(map[string]any))
		first["url"], targets[0], wanted["targets"] = to.String(), first, targets
		return
	}
	wanted["target_url"] = to.String()
}

// linkContainer ties a service that exists to the container of the file.
func (r *setupRun) linkContainer(id uint, wanted, have map[string]any) error {
	address, node := firstTarget(wanted)
	current, before := firstTarget(have)
	if sameValue(wanted["container"], have["container"]) && address == current && node == before {
		return nil
	}
	links := r.s.containers.store
	if isEmptyValue(wanted["container"]) {
		link, err := links.LinkOf(r.ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return links.Unlink(r.ctx, link.ID)
	}
	var container serviceContainerRequest
	data, _ := json.Marshal(wanted["container"])
	if json.Unmarshal(data, &container) != nil || r.s.validate.Struct(container) != nil {
		return errors.New("container needs a name and a port")
	}
	service, err := r.s.services.GetByID(r.ctx, id)
	if err != nil {
		return err
	}
	return r.s.linkContainer(r.ctx, service, &container)
}

// serviceRequest says what the file wants in the way the API expects it.
func (r *setupRun) serviceRequest(wanted, have, body map[string]any, update bool) error {
	if isEmptyValue(wanted["container"]) || update {
		delete(body, "container")
	}
	redirect := false
	if _, ok := body["delivery"]; ok {
		delivery, err := deliveryRequest(wanted["delivery"], have["delivery"])
		if err != nil {
			return err
		}
		body["delivery"] = delivery
	}
	if delivery, ok := wanted["delivery"].(map[string]any); ok {
		to, _ := delivery["redirect"].(map[string]any)
		redirect = to["on"] == true
	}
	touched := false
	for _, name := range []string{"target_url", "node_id", "clear_node_id", "targets"} {
		_, ok := body[name]
		touched = touched || ok
	}
	targets := wanted["targets"]
	if redirect || !touched || (targets == nil && !update) {
		return nil
	}
	if targets == nil {
		targets = []any{map[string]any{"url": wanted["target_url"], "node": wanted["node"]}}
	}
	list, err := r.innerRefs(targets)
	if err != nil {
		return err
	}
	for _, name := range []string{"target_url", "node_id", "clear_node_id"} {
		delete(body, name)
	}
	body["targets"] = list
	return nil
}

// deliveryRequest is complete, because the API keeps what is missing.
func deliveryRequest(value, have any) (map[string]any, error) {
	out := jsonMap(domain.ServiceDelivery{})
	stored, _ := have.(map[string]any)
	fields, ok := value.(map[string]any)
	if !ok && value != nil {
		return nil, errors.New("delivery must be names with values")
	}
	for name, item := range fields {
		inner, isMap := item.(map[string]any)
		switch base, _ := out[name].(map[string]any); {
		case item == nil:
		case name == "redirect" && isMap:
			if inner["on"] == true {
				to := maps.Clone(inner)
				delete(to, "on")
				out[name] = to
			}
		case base != nil && isMap:
			for key, part := range inner {
				if part != nil {
					base[key] = part
				}
			}
		case name == "request_headers":
			out[name] = openHeaders(item, stored[name])
		default:
			out[name] = item
		}
	}
	return out, nil
}

// openHeaders keeps the stored value of a header that comes without one.
func openHeaders(value, stored any) any {
	rules, ok := value.([]any)
	if !ok {
		return value
	}
	out := make([]any, 0, len(rules))
	for _, rule := range rules {
		if header, ok := rule.(map[string]any); ok {
			opened := openSecrets(header)
			if secret, ok := namedItem(stored, textOf(header["name"]))["value"].(storedSecret); ok && opened["value"] == nil && opened["remove"] != true {
				opened["value"] = secret.value
			}
			rule = opened
		}
		out = append(out, rule)
	}
	return out
}

// storeHubLabels leaves the services to applyHubLabels, only the running hub
// knows the containers.
func storeHubLabels(s *Server) stdhttp.HandlerFunc {
	return func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var req setupDockerSettings
		if !s.decodeAndValidate(w, r, &req) {
			return
		}
		if err := s.containers.store.AllowLabels(r.Context(), 0, req.Labels != nil && *req.Labels); err != nil {
			s.internalError(w, err)
			return
		}
		writeJSON(w, stdhttp.StatusOK, req)
	}
}

func applyHubLabels(ctx context.Context, s *Server, _ *setupRun, body map[string]any) error {
	return s.useLabels(ctx, 0, body[dockerLabels] == true)
}

func (s *Server) containerLinks(ctx context.Context) (map[uint]*domain.ServiceContainer, error) {
	links, err := s.containers.store.Links(ctx)
	out := make(map[uint]*domain.ServiceContainer, len(links))
	for i := range links {
		out[links[i].ServiceID] = &links[i]
	}
	return out, err
}

// networkLists are the fields that can name networks.
var networkLists = []string{"ip_allowlist", "ip_blocklist", "sources", "networks"}

// nameNetworks puts the names of networks in the place of their numbers.
func nameNetworks(value any, names map[uint]string) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			nameNetworks(item, names)
		}
	case map[string]any:
		for key, item := range typed {
			list, isList := item.([]any)
			if !isList || !slices.Contains(networkLists, key) {
				nameNetworks(item, names)
				continue
			}
			for i := range list {
				text, _ := list[i].(string)
				body, negated := strings.CutPrefix(text, "!")
				if id, ok := limits.ParseNetworkRef(body); ok && names[id] != "" {
					list[i] = limits.NetworkPrefix + names[id]
					if negated {
						list[i] = "!" + limits.NetworkPrefix + names[id]
					}
				}
			}
		}
	}
}
