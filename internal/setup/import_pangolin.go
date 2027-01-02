package setup

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"portlyn/internal/domain"
)

type blueprint struct {
	Sites    map[string]blueprintSite     `yaml:"sites"`
	Public   map[string]blueprintResource `yaml:"public-resources"`
	Proxy    map[string]blueprintResource `yaml:"proxy-resources"`
	Private  map[string]any               `yaml:"private-resources"`
	Client   map[string]any               `yaml:"client-resources"`
	Policies map[string]any               `yaml:"public-policies"`
}

type blueprintSite struct {
	Name string `yaml:"name"`
}

type blueprintResource struct {
	Name       string             `yaml:"name"`
	Protocol   string             `yaml:"protocol"`
	Mode       string             `yaml:"mode"`
	Policy     string             `yaml:"policy"`
	Domain     string             `yaml:"full-domain"`
	ProxyPort  int                `yaml:"proxy-port"`
	Enabled    *bool              `yaml:"enabled"`
	HostHeader string             `yaml:"host-header"`
	ServerName string             `yaml:"tls-server-name"`
	Proxied    bool               `yaml:"proxy-protocol"`
	ProxiedAs  int                `yaml:"proxy-protocol-version"`
	Headers    []blueprintHeader  `yaml:"request-headers"`
	OldHeaders []blueprintHeader  `yaml:"headers"`
	Answers    []blueprintHeader  `yaml:"response-headers"`
	Closed     *blueprintClosed   `yaml:"maintenance"`
	Targets    []*blueprintTarget `yaml:"targets"`
	Auth       map[string]any     `yaml:"auth"`
	Rules      []blueprintRule    `yaml:"rules"`
	Rest       map[string]any     `yaml:",inline"`
}

type blueprintTarget struct {
	Site      string          `yaml:"site"`
	Method    string          `yaml:"method"`
	Hostname  string          `yaml:"hostname"`
	Port      int             `yaml:"port"`
	Enabled   *bool           `yaml:"enabled"`
	Path      string          `yaml:"path"`
	PathMatch string          `yaml:"path-match"`
	Rewrite   string          `yaml:"rewrite-match"`
	RewriteTo string          `yaml:"rewrite-path"`
	Check     *blueprintCheck `yaml:"healthcheck"`
	Rest      map[string]any  `yaml:",inline"`
}

type blueprintCheck struct {
	Enabled  *bool  `yaml:"enabled"`
	Hostname string `yaml:"hostname"`
	Port     int    `yaml:"port"`
	Mode     string `yaml:"mode"`
	Path     string `yaml:"path"`
	Status   int    `yaml:"status"`
	Interval int    `yaml:"interval"`
	Headers  []any  `yaml:"headers"`
	Method   string `yaml:"method"`
}

type blueprintHeader struct {
	Name  string `yaml:"name"`
	Value string `yaml:"value"`
}

type blueprintClosed struct {
	Enabled bool   `yaml:"enabled"`
	Type    string `yaml:"type"`
	Title   string `yaml:"title"`
	Message string `yaml:"message"`
	Until   string `yaml:"estimated-time"`
}

type blueprintRule struct {
	Action   string `yaml:"action"`
	Match    string `yaml:"match"`
	Value    string `yaml:"value"`
	Priority int    `yaml:"priority"`
	Enabled  *bool  `yaml:"enabled"`
}

// blueprintIgnored changes nothing about who gets in or where they end up.
var blueprintIgnored = []string{"ssl", "labels", "request-logging", "tls", "scheme", "match-base-domain"}

func FromPangolin(data []byte) (*Import, error) {
	var source blueprint
	if err := yaml.Unmarshal(data, &source); err != nil {
		return nil, err
	}
	if len(source.Public)+len(source.Proxy)+len(source.Private)+len(source.Client)+len(source.Sites) == 0 {
		return nil, errors.New("this is no Pangolin blueprint")
	}
	out := newImport()
	resources := maps.Clone(source.Proxy)
	if resources == nil {
		resources = map[string]blueprintResource{}
	}
	maps.Copy(resources, source.Public)
	for _, key := range slices.Sorted(maps.Keys(resources)) {
		item := resources[key]
		if item.Name == "" {
			item.Name = key
		}
		mode := item.Mode
		if mode == "" {
			mode = item.Protocol
		}
		switch mode {
		case "", "http":
			out.pangolinService(item, source.Sites)
		case "tcp", "udp":
			out.pangolinPort(item, mode, source.Sites)
		default:
			out.leaveOut(item.Name, "%s resources", mode)
		}
	}
	for _, private := range []map[string]any{source.Private, source.Client} {
		for _, key := range slices.Sorted(maps.Keys(private)) {
			out.leaveOut(key, "private resource")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(source.Policies)) {
		out.leaveOut(key, "policy")
	}
	return out, nil
}

func (i *Import) pangolinTargets(item blueprintResource) []*blueprintTarget {
	for _, name := range slices.Sorted(maps.Keys(item.Rest)) {
		if !slices.Contains(blueprintIgnored, name) {
			i.leaveOut(item.Name, "%s", name)
		}
	}
	return slices.DeleteFunc(slices.Clone(item.Targets), func(target *blueprintTarget) bool {
		return target == nil || (target.Enabled != nil && !*target.Enabled)
	})
}

func (i *Import) pangolinNode(entry Entry, site string, sites map[string]blueprintSite) {
	if site == "" {
		return
	}
	if name := sites[site].Name; name != "" {
		site = name
	}
	i.ensure(Nodes, site)
	entry["node"] = site
}

// pangolinService makes one service of the targets with the same path.
func (i *Import) pangolinService(item blueprintResource, sites map[string]blueprintSite) {
	var paths []string
	goals := map[string][]*blueprintTarget{}
	for _, goal := range i.pangolinTargets(item) {
		path := "/" + strings.Trim(goal.Path, "/")
		if path != "/" && goal.PathMatch != "" && goal.PathMatch != "prefix" {
			i.leaveOut(item.Name, "target %s, because its path must match by %s", goal.Hostname, goal.PathMatch)
			continue
		}
		if others := goals[path]; len(others) > 0 && ((others[0].Method == "h2c") != (goal.Method == "h2c") || others[0].strips() != goal.strips() || len(others) == maxTargets) {
			i.leaveOut(item.Name, "target %s, it does not fit to the first one", goal.Hostname)
			continue
		}
		if goals[path] == nil {
			paths = append(paths, path)
		}
		goals[path] = append(goals[path], goal)
		for _, name := range slices.Sorted(maps.Keys(goal.Rest)) {
			if name != "internal-port" && name != "priority" && name != "name" {
				i.leaveOut(item.Name, "%s of target %s", name, goal.Hostname)
			}
		}
	}
	if len(paths) == 0 {
		i.leaveOut(item.Name, "it has no target")
	}
	delivery := i.pangolinDelivery(item)
	for _, path := range paths {
		entry := Entry{"name": item.Name, "pass_host_header": item.HostHeader == ""}
		own := maps.Clone(delivery)
		if path != "/" {
			entry["name"], entry["path"] = item.Name+" "+path, path
			if !goals[path][0].strips() {
				own["keep_path"] = true
			}
		}
		if goals[path][0].Method == "h2c" {
			own["http2"] = true
		}
		if len(own) > 0 {
			entry["delivery"] = own
		}
		if !i.address(entry, item.Domain) {
			i.leaveOut(item.Name, "no usable full-domain")
			return
		}
		if item.Enabled != nil && !*item.Enabled {
			entry["enabled"] = false
		}
		if item.ServerName != "" {
			entry["upstream_server_name"] = item.ServerName
		}
		i.pangolinGoals(entry, item.Name, goals[path], sites)
		i.pangolinAccess(entry, item)
		i.pangolinRules(entry, item)
		i.add(Services, entry)
	}
}

const maxTargets = 10

func (t *blueprintTarget) strips() bool {
	return t.Rewrite == "stripPrefix" && strings.Trim(t.RewriteTo, "/") == ""
}

func (i *Import) pangolinGoals(entry Entry, name string, goals []*blueprintTarget, sites map[string]blueprintSite) {
	var targets []any
	for _, goal := range goals {
		scheme := goal.Method
		if scheme == "" || scheme == "h2c" {
			scheme = "http"
		}
		one := Entry{"url": target(scheme, goal.Hostname, goal.Port)}
		i.pangolinNode(one, goal.Site, sites)
		if !slices.ContainsFunc(targets, func(other any) bool { return maps.Equal(other.(Entry), one) }) {
			targets = append(targets, one)
		}
		if goal.Rewrite != "" && !goal.strips() {
			i.leaveOut(name, "the new path of target %s", goal.Hostname)
		}
		i.pangolinCheck(entry, name, goal)
	}
	if len(targets) > 1 {
		entry["targets"], entry["spread_targets"] = targets, true
		return
	}
	first := targets[0].(Entry)
	entry["target_url"] = first["url"]
	if node, ok := first["node"]; ok {
		entry["node"] = node
	}
}

// pangolinCheck takes the first check, a service has one for all targets.
func (i *Import) pangolinCheck(entry Entry, name string, goal *blueprintTarget) {
	check := goal.Check
	if check == nil || (check.Enabled != nil && !*check.Enabled) {
		return
	}
	path := "/" + strings.TrimPrefix(check.Path, "/")
	known, taken := entry["health_path"]
	if check.Hostname != goal.Hostname || check.Port != goal.Port || (check.Mode != "" && check.Mode != "http") || len(check.Headers) > 0 ||
		(check.Method != "" && check.Method != "GET") || (taken && known != path) {
		i.leaveOut(name, "healthcheck of target %s", goal.Hostname)
		return
	}
	if taken {
		return
	}
	entry["health_path"] = path
	if check.Status != 0 {
		entry["health_status"] = check.Status
	}
	if check.Interval != 0 {
		entry["health_interval"] = min(max(check.Interval, 30), 900)
	}
}

func (i *Import) pangolinDelivery(item blueprintResource) map[string]any {
	out := map[string]any{}
	headers := i.pangolinHeaders(item.Name, slices.Concat(item.Headers, item.OldHeaders))
	if item.HostHeader != "" && !slices.ContainsFunc(headers, func(header any) bool {
		return strings.EqualFold(header.(map[string]any)["name"].(string), "Host")
	}) {
		headers = append(headers, map[string]any{"name": "Host", "value": item.HostHeader})
	}
	if len(headers) > 0 {
		out["request_headers"] = headers
	}
	if answers := i.pangolinHeaders(item.Name, item.Answers); len(answers) > 0 {
		out["response_headers"] = answers
	}
	if closed := item.Closed; closed != nil && closed.Enabled {
		page := map[string]any{"on": true}
		if closed.Type == "automatic" {
			page = map[string]any{"when_down": true}
		}
		if text := strings.TrimSpace(strings.TrimSpace(closed.Title) + "\n" + strings.TrimSpace(closed.Message)); text != "" {
			page["text"] = text
		}
		if closed.Until != "" {
			i.leaveOut(item.Name, "the estimated time of its maintenance")
		}
		out["maintenance"] = page
	}
	return out
}

func (i *Import) pangolinHeaders(name string, headers []blueprintHeader) []any {
	var out []any
	seen := map[string]bool{}
	for _, header := range headers {
		key := strings.ToLower(header.Name)
		if seen[key] {
			continue
		}
		seen[key] = true
		rule := map[string]any{"name": header.Name, "value": header.Value}
		if (domain.HeaderRule{Name: header.Name, Value: header.Value}).Secret() {
			variable := variableName(name + " " + header.Name)
			rule["value"] = map[string]any{"env": variable}
			i.leaveOut(name, "the value of the header %s, put it in the variable %s", header.Name, variable)
		}
		out = append(out, rule)
	}
	return out
}

// pangolinAccess never opens a service further than it was: whatever is not
// understood asks for an account.
func (i *Import) pangolinAccess(entry Entry, item blueprintResource) {
	set := func(name string) bool { return !isUnset(item.Auth[name]) }
	entry["access_policy"] = policy("authenticated")
	if item.Policy != "" {
		i.leaveOut(item.Name, "policy %s, it asks for an account instead", item.Policy)
		return
	}
	emails, _ := item.Auth["whitelist-users"].([]any)
	switch {
	case set("sso-enabled"):
		// Without roles only administrators and the listed people get in.
		entry["access_policy"] = map[string]any{"access_mode": "restricted", "allowed_roles": []any{"admin"}}
		if roles, _ := item.Auth["sso-roles"].([]any); len(roles) > 0 {
			var names []string
			for _, role := range roles {
				names = append(names, fmt.Sprint(role))
				i.ensure(Groups, fmt.Sprint(role))
			}
			entry["access_policy"] = map[string]any{"access_mode": "restricted", "allowed_groups": anyList(names)}
		}
		if people, _ := item.Auth["sso-users"].([]any); len(people) > 0 {
			entry["access_policy"].(map[string]any)["allowed_users"] = people
		}
		for _, name := range []string{"pincode", "whitelist-users"} {
			if set(name) {
				i.leaveOut(item.Name, "%s, because it also asks for an account", name)
			}
		}
	case set("pincode"):
		entry["access_method"] = "pin"
		variable := variableName("pin " + fmt.Sprint(entry["name"]))
		entry["access_method_config"] = map[string]any{"pin": map[string]any{"env": variable}}
		i.leaveOut(item.Name, "the PIN, put it in the variable %s", variable)
	case len(emails) > 0:
		entry["access_method"] = "email_code"
		entry["access_method_config"] = map[string]any{"allowed_emails": emails}
	case !set("password") && !set("basic-auth") && !set("mtls") && !set("auto-login-idp") && !hasMTLS(item):
		entry["access_policy"] = policy("public")
	}
	for _, name := range []string{"password", "basic-auth", "auto-login-idp", "mtls"} {
		if set(name) {
			i.leaveOut(item.Name, "%s", name)
		}
	}
}

func hasMTLS(item blueprintResource) bool {
	return !isUnset(item.Rest["mtls"])
}

func isUnset(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case bool:
		return !typed
	case string:
		return typed == ""
	case []any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	}
	return false
}

var notInNames = regexp.MustCompile(`[^A-Z0-9]+`)

func variableName(name string) string {
	return strings.Trim(notInNames.ReplaceAllString(strings.ToUpper(name), "_"), "_")
}

func (i *Import) pangolinRules(entry Entry, item blueprintResource) {
	rules := slices.Clone(item.Rules)
	slices.SortStableFunc(rules, func(a, b blueprintRule) int { return a.Priority - b.Priority })
	actions := map[string]string{"allow": "allow", "deny": "deny", "pass": "authenticate"}
	var out []any
	for _, rule := range rules {
		if rule.Enabled != nil && !*rule.Enabled {
			continue
		}
		field := map[string]string{"cidr": "sources", "ip": "sources", "path": "paths", "method": "methods"}[rule.Match]
		plainPath := strings.TrimSuffix(strings.TrimSuffix(rule.Value, "*"), "/")
		if field == "" || actions[rule.Action] == "" || (field == "paths" && strings.ContainsAny(plainPath, "*?[")) {
			i.leaveOut(item.Name, "rule to %s %s %s", rule.Action, rule.Match, rule.Value)
			if rule.Action == "deny" && entry["access_policy"].(map[string]any)["access_mode"] == "public" {
				entry["access_policy"] = policy("authenticated")
				i.leaveOut(item.Name, "public access, because that rule is missing")
			}
			continue
		}
		values := []any{rule.Value}
		if field == "methods" {
			values = nil
			for method := range strings.SplitSeq(rule.Value, ",") {
				values = append(values, strings.ToUpper(strings.TrimSpace(method)))
			}
		}
		out = append(out, map[string]any{"action": actions[rule.Action], field: values})
	}
	if len(out) > 0 {
		entry["access_rules"] = out
	}
}

func (i *Import) pangolinPort(item blueprintResource, protocol string, sites map[string]blueprintSite) {
	targets := i.pangolinTargets(item)
	if len(targets) == 0 || item.ProxyPort == 0 {
		i.leaveOut(item.Name, "it has no target or no proxy-port")
		return
	}
	if len(targets) > 1 {
		i.leaveOut(item.Name, "all targets but the first")
	}
	entry := Entry{"name": item.Name, "protocol": protocol, "listen_port": item.ProxyPort, "target_host": targets[0].Hostname}
	if targets[0].Port != item.ProxyPort {
		entry["target_port"] = targets[0].Port
	}
	if item.Proxied && protocol == "tcp" {
		entry["proxy_protocol"], entry["proxy_protocol_version"] = true, max(item.ProxiedAs, 1)
	}
	if item.Enabled != nil && !*item.Enabled {
		entry["enabled"] = false
	}
	if len(item.Rules) > 0 {
		entry["enabled"] = false
		i.leaveOut(item.Name, "the rules, so the port is off")
	}
	i.pangolinNode(entry, targets[0].Site, sites)
	i.add(Ports, entry)
}
