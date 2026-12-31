package http

import (
	"context"
	"encoding/json"
	stdhttp "net/http"
	"reflect"
	"slices"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/setup"
)

// setupKind says how the entries of one section map to the API. The fields
// come from the request types, so a new field of the API works in files too.
type setupKind struct {
	section string
	word    string
	api     string
	request any
	// key is the field that names an entry.
	key string
	// rename lists request fields that refer to something else by number, and
	// what they are called in the file, where they refer to it by name.
	rename map[string]setupRef
	skip   []string
	// whole is set when an update needs every field and not only the changed ones.
	whole bool
	// later are fields that only an update accepts.
	later    []setupField
	defaults map[string]any
	// tidy gives entries that mean the same the same form.
	tidy   func(map[string]any) error
	create func(*Server) stdhttp.HandlerFunc
	update func(*Server) stdhttp.HandlerFunc
	remove func(*Server) stdhttp.HandlerFunc
}

type setupRef struct {
	field   string
	section string
}

type setupField struct {
	name string
	typ  reflect.Type
	tag  string
	ref  *setupRef
	// index is the place in the request, also inside of embedded ones.
	index []int
}

// setupInnerRefs are the references inside of other fields.
var setupInnerRefs = map[string]setupRef{
	"allowed_groups":         {"allowed_groups", setup.Groups},
	"allowed_service_groups": {"allowed_service_groups", setup.ServiceGroups},
	"allowed_users":          {"allowed_users", setup.Users},
	"provider_ids":           {"providers", setup.SignInProviders},
	"group_id":               {"group", setup.Groups},
	"node_id":                {"node", setup.Nodes},
}

// setupInnerSkip are fields inside of others that only mean something to the API.
var setupInnerSkip = []string{"id", "hidden"}

// setupAuthority has a name for readers, the hub takes it from the certificate.
type setupAuthority struct {
	Name string `json:"name"`
	createClientAuthorityRequest
}

var setupKinds = []setupKind{
	{
		section: setup.Nodes, word: "node", api: "nodes", key: "name", request: createNodeRequest{},
		skip:   []string{"last_seen_at", "version", "status"},
		later:  []setupField{{name: dockerLabels, typ: reflect.TypeFor[bool]()}},
		create: func(s *Server) stdhttp.HandlerFunc { return s.handleCreateNode },
		update: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateNode },
		remove: func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteNode },
		defaults: map[string]any{
			"heartbeat_auth_mode": "token",
		},
	},
	{
		section: setup.Networks, word: "network", api: "networks", key: "name", request: namedNetworkRequest{}, whole: true,
		rename:   map[string]setupRef{"node_id": {"node", setup.Nodes}},
		defaults: map[string]any{"kind": domain.NetworkKindAddresses},
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreateNamedNetwork },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateNamedNetwork },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteNamedNetwork },
	},
	{
		section: setup.Users, word: "user", api: "users", key: "email", request: createUserRequest{},
		defaults: map[string]any{"role": domain.RoleViewer, "active": true},
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreateUser },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateUser },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteUser },
	},
	{
		section: setup.Groups, word: "group", api: "groups", key: "name", request: createGroupRequest{},
		later:  []setupField{{name: "members", typ: reflect.TypeFor[[]string]()}},
		create: func(s *Server) stdhttp.HandlerFunc { return s.handleCreateGroup },
		update: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateGroup },
		remove: func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteGroup },
	},
	{
		section: setup.SignInProviders, word: "sign-in provider", api: "sign-in-providers", key: "name", request: signInProviderRequest{}, whole: true,
		defaults: map[string]any{"enabled": true, "newcomers": domain.NewcomersNobody, "require_verified_email": true},
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreateSignInProvider },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateSignInProvider },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteSignInProvider },
	},
	{
		section: setup.ClientAuthorities, word: "client authority", api: "client-authorities", key: "name", request: setupAuthority{},
		skip:   []string{"private_key_pem"},
		tidy:   tidyAuthority,
		create: func(s *Server) stdhttp.HandlerFunc { return s.handleCreateClientAuthority },
		remove: func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteClientAuthority },
	},
	{
		section: setup.DNSProviders, word: "DNS provider", api: "dns-providers", key: "name", request: createDNSProviderRequest{},
		defaults: map[string]any{"is_active": true},
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreateDNSProvider },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateDNSProvider },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteDNSProvider },
	},
	{
		section: setup.Domains, word: "domain", api: "domains", key: "name", request: createDomainRequest{},
		rename:   map[string]setupRef{"dns_provider_id": {"dns_provider", setup.DNSProviders}},
		skip:     []string{"auto_certificate"},
		defaults: map[string]any{"type": "root"},
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreateDomain },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateDomain },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteDomain },
	},
	{
		section: setup.ServiceGroups, word: "service group", api: "service-groups", key: "name", request: createServiceGroupRequest{},
		skip:     []string{"service_ids"},
		defaults: map[string]any{"default_access_policy": map[string]any{"access_mode": domain.AccessModeAuthenticated}},
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreateServiceGroup },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateServiceGroup },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteServiceGroup },
	},
	{
		section: setup.Services, word: "service", api: "services", key: "name", request: createServiceRequest{},
		rename: map[string]setupRef{
			"domain_id":         {"domain", setup.Domains},
			"node_id":           {"node", setup.Nodes},
			"service_group_ids": {"service_groups", setup.ServiceGroups},
		},
		skip:  []string{"node", "clear_node_id", "auth_policy"},
		later: []setupField{{name: "enabled", typ: reflect.TypeFor[bool]()}},
		defaults: map[string]any{
			"path": "/", "tls_mode": "offload", "enabled": true,
			"access_policy": map[string]any{"access_mode": domain.AccessModeAuthenticated},
		},
		tidy:   tidyService,
		create: func(s *Server) stdhttp.HandlerFunc { return s.handleCreateService },
		update: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateService },
		remove: func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteService },
	},
	{
		section: setup.Ports, word: "port", api: "port-forwards", key: "name", request: createPortForwardRequest{},
		rename: map[string]setupRef{
			"node_id": {"node", setup.Nodes}, "start_page_groups": {"start_page_groups", setup.Groups}, "start_page_users": {"start_page_users", setup.Users},
		},
		defaults: map[string]any{"port_count": float64(1), "enabled": true, "protocol": domain.PortProtocolTCP, "proxy_protocol_version": float64(2)},
		tidy:     tidyPort,
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreatePortForward },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdatePortForward },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeletePortForward },
	},
	{
		section: setup.Webhooks, word: "webhook", api: "audit-webhooks", key: "name", request: createAuditWebhookRequest{},
		later:    []setupField{{name: "secret", typ: reflect.TypeFor[string]()}},
		defaults: map[string]any{"format": "generic", "active": true},
		create:   func(s *Server) stdhttp.HandlerFunc { return s.handleCreateAuditWebhook },
		update:   func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateAuditWebhook },
		remove:   func(s *Server) stdhttp.HandlerFunc { return s.handleDeleteAuditWebhook },
	},
}

func setupKindOf(section string) *setupKind {
	for i := range setupKinds {
		if setupKinds[i].section == section {
			return &setupKinds[i]
		}
	}
	return nil
}

// fields returns what an entry can contain, the name first.
func (k *setupKind) fields() []setupField {
	out := requestFields(reflect.TypeOf(k.request), func(field *setupField) bool {
		if slices.Contains(k.skip, field.name) {
			return false
		}
		if ref, ok := k.rename[field.name]; ok {
			field.name, field.ref = ref.field, &ref
		}
		return true
	})
	return append(out, k.later...)
}

func requestFields(typ reflect.Type, keep func(*setupField) bool) []setupField {
	var out []setupField
	for _, item := range reflect.VisibleFields(typ) {
		if item.Anonymous {
			continue
		}
		name, _, _ := strings.Cut(item.Tag.Get("json"), ",")
		field := setupField{name: name, typ: item.Type, tag: item.Tag.Get("validate"), index: item.Index}
		if name == "delivery" {
			field.typ = reflect.TypeFor[domain.StoredDelivery]()
		}
		if keep(&field) {
			out = append(out, field)
		}
	}
	return out
}

// SetupFieldOrder lists the fields of a section in the order of the API.
func SetupFieldOrder(section string) []string {
	kind := setupKindOf(section)
	names := make([]string, 0, 32)
	for _, field := range kind.fields() {
		names = append(names, field.name)
	}
	return names
}

// dockerLabels is the name of a setting and of a field of nodes.
const dockerLabels = "docker_labels"

type setupDockerSettings struct {
	Labels *bool `json:"docker_labels"`
}

type setupSettingGroup struct {
	path    string
	request any
	// prefix keeps names apart that only make sense on their own page, the
	// plain ones do without.
	prefix  string
	plain   []string
	handler func(*Server) stdhttp.HandlerFunc
	// live puts stored settings into effect in the running hub.
	live func(ctx context.Context, s *Server, run *setupRun, body map[string]any) error
}

func (g setupSettingGroup) name(field string) string {
	if slices.Contains(g.plain, field) {
		return field
	}
	return g.prefix + field
}

// setupSettings are the requests that change settings.
var setupSettings = []setupSettingGroup{
	{path: "/api/v1/settings/auth", request: updateAuthSettingsRequest{}, live: moveDashboardSetup, handler: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateAuthSettings }},
	{path: "/api/v1/settings/alerts", request: updateAlertSettingsRequest{}, prefix: "alert_", handler: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateAlertSettings }},
	{path: "/api/v1/settings/network", request: updateNetworkSettingsRequest{}, live: replaySettings((*Server).handleUpdateNetworkSettings), handler: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateNetworkSettings }},
	{path: "/api/v1/tunnel/settings", request: updateTunnelSettingsRequest{}, prefix: "tunnel_", plain: []string{"devices_per_person"}, live: switchTunnel, handler: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateTunnelSettings }},
	{path: "/api/v1/settings/https", request: updateHTTPSSettingsRequest{}, live: applyHTTPSSetup, handler: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateHTTPSSettings }},
	{path: "/api/v1/settings/request-log", request: updateRequestLogSettingsRequest{}, prefix: "request_log_", plain: []string{"traffic_limit_gb"}, live: replaySettings((*Server).handleUpdateRequestLogSettings), handler: func(s *Server) stdhttp.HandlerFunc { return s.handleUpdateRequestLogSettings }},
	{request: setupDockerSettings{}, live: applyHubLabels, handler: storeHubLabels},
}

func setupSettingFields() []setupField {
	var out []setupField
	for _, group := range setupSettings {
		out = append(out, requestFields(reflect.TypeOf(group.request), func(field *setupField) bool {
			field.name = group.name(field.name)
			return true
		})...)
	}
	return out
}

func jsonMap(value any) map[string]any {
	data, _ := json.Marshal(value)
	out := map[string]any{}
	_ = json.Unmarshal(data, &out)
	return out
}

func isEmptyValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return typed == ""
	case bool:
		return !typed
	case float64:
		return typed == 0
	case []any:
		return len(typed) == 0
	case map[string]any:
		for _, item := range typed {
			if !isEmptyValue(item) {
				return false
			}
		}
		return true
	}
	return false
}
