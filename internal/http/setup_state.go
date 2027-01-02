package http

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
	"portlyn/internal/setup"
)

// storedSecret stands for a secret the hub has. It must never be shown.
type storedSecret struct {
	value string
	same  func(string) bool
}

type setupItem struct {
	id     uint
	fields map[string]any
	// foreign entries are not made by hand and stay out of files.
	foreign bool
}

func (i setupItem) name(kind *setupKind) string {
	name, _ := i.fields[kind.key].(string)
	return name
}

// setupState is what the hub has, in the words of the file.
type setupState struct {
	settings map[string]any
	items    map[string][]setupItem
	hosts    []string
	stored   *domain.AppSettings
	nodes    []domain.Node
	networks map[uint]string
}

func (s *Server) readSetup(ctx context.Context) (*setupState, error) {
	state := &setupState{items: map[string][]setupItem{}}
	settings, err := s.appSettings.Get(ctx)
	if err != nil {
		return nil, err
	}
	state.stored, state.settings = settings, settingsFields(settings)

	hosts, err := s.containers.store.Hosts(ctx)
	if err != nil {
		return nil, err
	}
	labels := map[uint]bool{}
	for _, item := range hosts {
		labels[item.NodeID] = item.LabelsAllowed
	}
	state.settings[dockerLabels] = labels[0]

	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return nil, err
	}
	state.nodes = nodes
	nodeNames := map[uint]string{}
	for _, item := range nodes {
		nodeNames[item.ID] = item.Name
		fields := jsonMap(item)
		fields[dockerLabels] = labels[item.ID]
		state.add(setup.Nodes, item.ID, fields, false)
	}
	named, err := s.namedNetworks.List(ctx)
	if err != nil {
		return nil, err
	}
	state.networks = map[uint]string{}
	for _, item := range named {
		state.networks[item.ID] = item.Name
		fields := jsonMap(item)
		fields["node"] = nameOf(item.NodeID, nodeNames)
		state.add(setup.Networks, item.ID, fields, false)
	}
	users, err := s.users.List(ctx)
	if err != nil {
		return nil, err
	}
	userNames := map[uint]string{}
	for _, item := range users {
		userNames[item.ID] = item.Email
		fields := jsonMap(item)
		// People change their password, so the one in a file is only the first.
		fields["password"] = storedSecret{same: func(string) bool { return true }}
		state.add(setup.Users, item.ID, fields, item.AuthProvider != domain.AuthProviderLocal)
	}
	groups, err := s.groups.List(ctx)
	if err != nil {
		return nil, err
	}
	groupNames := map[uint]string{}
	for _, item := range groups {
		groupNames[item.ID] = item.Name
		// Those a sign-in provider put there come and go with their sign-ins.
		members, err := s.groups.ListEmailsByHand(ctx, item.ID)
		if err != nil {
			return nil, err
		}
		fields := jsonMap(item)
		emails := make([]any, 0, len(members))
		for _, email := range members {
			emails = append(emails, email)
		}
		fields["members"] = sorted(emails)
		state.add(setup.Groups, item.ID, fields, item.IsSystemGroup)
	}
	signIn, err := s.auth.SignInProviders().List(ctx)
	if err != nil {
		return nil, err
	}
	signInNames := map[uint]string{}
	for _, item := range signIn {
		signInNames[item.ID] = item.Name
		fields := jsonMap(item)
		if item.IssuerURL == auth.DefaultProviderAddress(item.Kind) {
			delete(fields, "issuer_url")
		}
		if item.ClientSecret != "" {
			fields["client_secret"] = plainSecret(item.ClientSecret)
		}
		mappings := []any{}
		for _, mapping := range item.GroupMappings {
			if group, ok := groupNames[mapping.GroupID]; ok {
				mappings = append(mappings, map[string]any{"group": group, "values": texts(mapping.Values)})
			}
		}
		fields["group_mappings"] = mappings
		state.add(setup.SignInProviders, item.ID, fields, false)
	}
	methodConfig := func(method string, config domain.JSONObject) map[string]any {
		out := accessConfigFields(method, config)
		if ids := domain.ProviderIDs(domain.JSONObject{"provider_ids": out["provider_ids"]}); len(ids) > 0 {
			names := make([]any, 0, len(ids))
			for _, id := range ids {
				// Without one that is gone, the service would accept every provider.
				names = append(names, firstNonEmpty(signInNames[id], fmt.Sprintf("deleted provider %d", id)))
			}
			out["providers"] = sorted(names)
		}
		delete(out, "provider_ids")
		return out
	}
	authorities, err := s.clientCerts.Authorities(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range authorities {
		// Without its list of revoked certificates the own one would let them in.
		state.add(setup.ClientAuthorities, item.ID, jsonMap(item), !item.Uploaded || !time.Now().Before(item.ExpiresAt))
	}
	providers, err := s.dnsProviders.List(ctx)
	if err != nil {
		return nil, err
	}
	providerNames := map[uint]string{}
	for _, item := range providers {
		providerNames[item.ID] = item.Name
		fields := jsonMap(item)
		config := map[string]any{}
		kind, _ := dnsprovider.TypeOf(item.Type)
		if item.ConfigEncrypted != "" {
			values, err := s.dataDecryptJSON(item.ConfigEncrypted)
			if err != nil {
				return nil, err
			}
			for key, value := range values {
				if value == "" {
					continue
				}
				if kind.Shown(key) {
					config[key] = value
				} else {
					config[key] = plainSecret(value)
				}
			}
		}
		fields["config"] = config
		state.add(setup.DNSProviders, item.ID, fields, false)
	}
	domains, err := s.domains.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range domains {
		fields := jsonMap(item)
		fields["dns_provider"] = nameOf(item.DNSProviderID, providerNames)
		state.add(setup.Domains, item.ID, fields, false)
	}
	serviceGroups, err := s.serviceGroups.List(ctx)
	if err != nil {
		return nil, err
	}
	serviceGroupNames := map[uint]string{}
	for _, item := range serviceGroups {
		serviceGroupNames[item.ID] = item.Name
	}
	policy := func(value domain.AccessPolicy) map[string]any {
		return map[string]any{
			"access_mode":            value.AccessMode,
			"allowed_roles":          texts(value.AllowedRoles),
			"allowed_groups":         namesOf(value.AllowedGroups, groupNames),
			"allowed_service_groups": namesOf(value.AllowedServiceGroups, serviceGroupNames),
			"allowed_users":          namesOf(value.AllowedUsers, userNames),
		}
	}
	for _, item := range serviceGroups {
		fields := jsonMap(domain.ServiceGroup{Name: item.Name, Description: item.Description, AccessMethod: item.AccessMethod, AccessRules: item.AccessRules})
		fields["default_access_policy"] = policy(item.DefaultAccessPolicy)
		fields["access_method_config"] = methodConfig(item.AccessMethod, item.AccessMethodConfig)
		state.add(setup.ServiceGroups, item.ID, fields, false)
	}
	services, err := s.services.List(ctx)
	if err != nil {
		return nil, err
	}
	links, err := s.containerLinks(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range services {
		fields, link := jsonMap(item), links[item.ID]
		groups := make([]uint, 0, len(item.ServiceGroups))
		for _, group := range item.ServiceGroups {
			groups = append(groups, group.ID)
		}
		fields["domain"] = item.Domain.Name
		s.addServiceFields(fields, item, link, nodeNames)
		fields["service_groups"] = namesOf(groups, serviceGroupNames)
		fields["access_policy"] = policy(domain.AccessPolicy{
			AccessMode: item.AccessMode, AllowedRoles: item.AllowedRoles,
			AllowedGroups: item.AllowedGroups, AllowedServiceGroups: item.AllowedServiceGroups, AllowedUsers: item.AllowedUsers,
		})
		fields["access_method_config"] = methodConfig(item.AccessMethod, item.AccessMethodConfig)
		state.add(setup.Services, item.ID, fields, link != nil && link.ByLabel)
		state.hosts = append(state.hosts, domain.ServiceHost(item))
	}
	ports, err := s.portForwards.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range ports {
		fields := jsonMap(item)
		fields["node"] = nameOf(item.NodeID, nodeNames)
		fields["start_page_groups"] = namesOf(item.StartPageGroups, groupNames)
		fields["start_page_users"] = namesOf(item.StartPageUsers, userNames)
		state.add(setup.Ports, item.ID, fields, false)
	}
	webhooks, err := s.auditWebhooks.List(ctx)
	if err != nil {
		return nil, err
	}
	for _, item := range webhooks {
		fields := jsonMap(item)
		// The addresses of chat programs work like a password.
		fields["url"] = plainSecret(item.URL)
		if item.Format == "generic" && item.SecretEncrypted != "" {
			fields["secret"] = plainSecret(item.SecretEncrypted)
		}
		state.add(setup.Webhooks, item.ID, fields, false)
	}
	return state, nil
}

func (st *setupState) add(section string, id uint, all map[string]any, foreign bool) {
	item := setupItem{id: id, fields: map[string]any{}, foreign: foreign}
	for _, field := range setupKindOf(section).fields() {
		if value, ok := all[field.name]; ok {
			item.fields[field.name] = value
		}
	}
	nameNetworks(item.fields, st.networks)
	st.items[section] = append(st.items[section], item)
}

func plainSecret(value string) storedSecret {
	return storedSecret{value: value, same: func(other string) bool { return strings.TrimSpace(other) == strings.TrimSpace(value) }}
}

func accessConfigFields(method string, config domain.JSONObject) map[string]any {
	out := jsonMap(sanitizeAccessMethodConfig(method, config))
	delete(out, "pin_configured")
	if hash := stringValueFromAny(config["pin_hash"]); hash != "" && proxyMethod(method) == domain.AccessMethodPIN {
		out["pin"] = storedSecret{same: func(pin string) bool { return auth.CheckPassword(hash, strings.TrimSpace(pin)) == nil }}
	}
	return out
}

func settingsFields(item *domain.AppSettings) map[string]any {
	all := jsonMap(item)
	all["update_check_enabled"] = !item.UpdateCheckDisabled
	rules := requestLogRules(item)
	all["request_log_enabled"], all["request_log_days"], all["request_log_addresses"] = !rules.Off, float64(rules.Days), rules.Addresses
	for name, value := range map[string]string{
		"smtp_password":    item.SMTPPassword,
		"crowdsec_api_key": item.CrowdSecAPIKeyEncrypted,
	} {
		if strings.TrimSpace(value) != "" {
			all[name] = plainSecret(value)
		}
	}
	out := map[string]any{}
	for _, field := range setupSettingFields() {
		if value, ok := all[field.name]; ok {
			out[field.name] = value
		}
	}
	return out
}

func nameOf(id *uint, names map[uint]string) any {
	if id == nil {
		return ""
	}
	return names[*id]
}

func namesOf(ids []uint, names map[uint]string) []any {
	out := make([]any, 0, len(ids))
	for _, id := range ids {
		if name, ok := names[id]; ok {
			out = append(out, name)
		}
	}
	return sorted(out)
}

func texts(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}

func sorted(values []any) []any {
	sort.Slice(values, func(i, j int) bool {
		a, _ := values[i].(string)
		b, _ := values[j].(string)
		return a < b
	})
	return values
}

func sameValue(a, b any) bool {
	if secret, ok := a.(storedSecret); ok {
		if _, both := b.(storedSecret); both {
			return true
		}
		text, isText := b.(string)
		return b == nil || (isText && (text == "" || secret.same(text)))
	}
	if _, ok := b.(storedSecret); ok {
		return sameValue(b, a)
	}
	left, leftOK := a.(map[string]any)
	right, rightOK := b.(map[string]any)
	if (leftOK || a == nil) && (rightOK || b == nil) {
		for key := range left {
			if !sameValue(left[key], right[key]) {
				return false
			}
		}
		for key := range right {
			if _, seen := left[key]; !seen && !sameValue(nil, right[key]) {
				return false
			}
		}
		return true
	}
	list, listOK := a.([]any)
	other, otherOK := b.([]any)
	if listOK && otherOK {
		return slices.EqualFunc(list, other, sameValue)
	}
	return (isEmptyValue(a) && isEmptyValue(b)) || reflect.DeepEqual(a, b)
}
