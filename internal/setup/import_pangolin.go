package setup

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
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
	Targets    []*blueprintTarget `yaml:"targets"`
	Auth       map[string]any     `yaml:"auth"`
	Rules      []blueprintRule    `yaml:"rules"`
	Rest       map[string]any     `yaml:",inline"`
}

type blueprintTarget struct {
	Site      string         `yaml:"site"`
	Method    string         `yaml:"method"`
	Hostname  string         `yaml:"hostname"`
	Port      int            `yaml:"port"`
	Enabled   *bool          `yaml:"enabled"`
	Path      string         `yaml:"path"`
	PathMatch string         `yaml:"path-match"`
	Rest      map[string]any `yaml:",inline"`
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

func (i *Import) pangolinService(item blueprintResource, sites map[string]blueprintSite) {
	paths := map[string]bool{}
	for _, goal := range i.pangolinTargets(item) {
		path := "/" + strings.Trim(goal.Path, "/")
		switch {
		case goal.Method == "h2c":
			i.leaveOut(item.Name, "target %s with h2c", goal.Hostname)
			continue
		case path != "/" && goal.PathMatch != "" && goal.PathMatch != "prefix":
			i.leaveOut(item.Name, "target %s, because its path must match by %s", goal.Hostname, goal.PathMatch)
			continue
		case paths[path]:
			i.leaveOut(item.Name, "target %s, a service has one target", goal.Hostname)
			continue
		}
		paths[path] = true
		for _, name := range slices.Sorted(maps.Keys(goal.Rest)) {
			if name != "internal-port" && name != "priority" && name != "name" {
				i.leaveOut(item.Name, "%s of target %s", name, goal.Hostname)
			}
		}
		scheme := goal.Method
		if scheme == "" {
			scheme = "http"
		}
		entry := Entry{"name": item.Name, "target_url": target(scheme, goal.Hostname, goal.Port), "pass_host_header": item.HostHeader == ""}
		if path != "/" {
			entry["name"], entry["path"] = item.Name+" "+path, path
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
		i.pangolinNode(entry, goal.Site, sites)
		i.pangolinAccess(entry, item)
		i.pangolinRules(entry, item)
		i.add(Services, entry)
	}
	if len(paths) == 0 {
		i.leaveOut(item.Name, "it has no target")
	}
	if item.HostHeader != "" {
		i.leaveOut(item.Name, "host-header")
	}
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
		if set("sso-users") {
			i.leaveOut(item.Name, "sso-users, put them in a group that may use it")
		}
		for _, name := range []string{"pincode", "whitelist-users"} {
			if set(name) {
				i.leaveOut(item.Name, "%s, because it also asks for an account", name)
			}
		}
	case set("pincode"):
		entry["access_method"] = "pin"
		variable := pinVariable(fmt.Sprint(entry["name"]))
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

func pinVariable(name string) string {
	return "PIN_" + strings.Trim(notInNames.ReplaceAllString(strings.ToUpper(name), "_"), "_")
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
		field := map[string]string{"cidr": "sources", "ip": "sources", "path": "paths"}[rule.Match]
		plainPath := strings.TrimSuffix(strings.TrimSuffix(rule.Value, "*"), "/")
		if field == "" || actions[rule.Action] == "" || (field == "paths" && strings.ContainsAny(plainPath, "*?[")) {
			i.leaveOut(item.Name, "rule to %s %s %s", rule.Action, rule.Match, rule.Value)
			if rule.Action == "deny" && entry["access_policy"].(map[string]any)["access_mode"] == "public" {
				entry["access_policy"] = policy("authenticated")
				i.leaveOut(item.Name, "public access, because that rule is missing")
			}
			continue
		}
		out = append(out, map[string]any{"action": actions[rule.Action], field: []any{rule.Value}})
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
		entry["proxy_protocol"] = true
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
