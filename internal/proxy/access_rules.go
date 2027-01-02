package proxy

import (
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"

	"portlyn/internal/access"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

var ruleMethods = []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions}

var changingMethods = []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}

// otherReadingMethods change nothing either. WebDAV has more that do, such as
// MOVE.
var otherReadingMethods = []string{"PROPFIND", "REPORT", "SEARCH", "QUERY", http.MethodTrace}

type compiledAccessRule struct {
	Index    int
	Name     string
	Action   string
	Group    string
	Include  []ruleSource
	Exclude  []ruleSource
	Methods  []string
	Patterns [][]string
	AnyPath  bool
}

// ruleRequest is what rules look at. Methods holds more than one entry when the
// request claims to be something else.
type ruleRequest struct {
	Addr    netip.Addr
	Path    string
	Methods []string
}

// requestMethods also names the method an app may take from a header. A WebSocket
// carries anything, so it counts as writing.
func requestMethods(r *http.Request) []string {
	methods := []string{strings.ToUpper(r.Method)}
	if r.Header.Get("Upgrade") != "" {
		methods = append(methods, http.MethodPost)
	}
	for name, values := range r.Header {
		if !slices.Contains(methodOverrideHeaders, dashed(name)) {
			continue
		}
		for _, value := range values {
			methods = append(methods, strings.ToUpper(strings.TrimSpace(value)))
		}
	}
	return methods
}

func compileAccessRules(rules []domain.AccessRule) ([]compiledAccessRule, error) {
	out := make([]compiledAccessRule, 0, len(rules))
	for i, rule := range rules {
		action := strings.ToLower(strings.TrimSpace(rule.Action))
		switch action {
		case domain.AccessRuleAllow, domain.AccessRuleAuthenticate, domain.AccessRuleDeny:
		default:
			return nil, fmt.Errorf("access rule %d: unknown action %q", i+1, rule.Action)
		}
		include, exclude, err := parseRuleSources(rule.Sources)
		if err != nil {
			return nil, fmt.Errorf("access rule %d: %w", i+1, err)
		}
		for _, method := range rule.Methods {
			if !slices.Contains(ruleMethods, method) {
				return nil, fmt.Errorf("access rule %d: unknown method %q", i+1, method)
			}
		}
		compiled := compiledAccessRule{
			Index:   i + 1,
			Name:    strings.TrimSpace(rule.Name),
			Action:  action,
			Include: include,
			Exclude: exclude,
			Methods: rule.Methods,
		}
		for _, raw := range rule.Paths {
			pattern, ok := compileAccessRulePath(raw)
			if !ok {
				continue
			}
			compiled.Patterns = append(compiled.Patterns, pattern)
		}
		compiled.AnyPath = len(compiled.Patterns) == 0
		out = append(out, compiled)
	}
	return out, nil
}

// compileServiceRules puts the rules of the service before those of the group
// it takes its access from, so that a service can make exceptions.
func compileServiceRules(service domain.Service, own []domain.AccessRule, group *domain.ServiceGroup) ([]compiledAccessRule, error) {
	out, err := compileAccessRules(own)
	if err != nil {
		return nil, err
	}
	if group != nil {
		shared, err := compileAccessRules(group.AccessRules)
		if err != nil {
			return nil, fmt.Errorf("service group %d: %w", group.ID, err)
		}
		for i := range shared {
			shared[i].Group = group.Name
		}
		out = append(out, shared...)
	}
	for i := range out {
		out[i].Action = ruleActionFor(service, out[i].Action)
	}
	return out, nil
}

func compileAccessRulePath(raw string) ([]string, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return nil, false
	}
	return strings.FieldsFunc(value, func(r rune) bool { return r == '/' }), true
}

// matches looks the address up last, most rules are settled by then.
func (r compiledAccessRule) matches(checker limits.Checker, request ruleRequest) answer {
	if !r.coversPath(request.Path) || !r.coversMethods(request.Methods) {
		return no
	}
	return r.comesFrom(checker, request.Addr)
}

// coversMethods asks a rule that lets people in for all methods the request may
// stand for, the others for any of them. A rule against all changes also counts
// for methods that a rule cannot name.
func (r compiledAccessRule) coversMethods(methods []string) bool {
	if len(r.Methods) == 0 {
		return true
	}
	named := func(method string) bool {
		return slices.Contains(r.Methods, method) || method == http.MethodHead && slices.Contains(r.Methods, http.MethodGet)
	}
	if r.Action == domain.AccessRuleAllow {
		return !slices.ContainsFunc(methods, func(method string) bool { return !named(method) })
	}
	againstChanges := !slices.ContainsFunc(changingMethods, func(method string) bool { return !slices.Contains(r.Methods, method) })
	return slices.ContainsFunc(methods, func(method string) bool {
		return named(method) || againstChanges && !slices.Contains(ruleMethods, method) && !slices.Contains(otherReadingMethods, method)
	})
}

func (r compiledAccessRule) coversPath(path string) bool {
	raw := r.coversPlainPath(path)
	stripped := stripPathParams(path)
	if stripped == path {
		return raw
	}
	if r.Action == domain.AccessRuleAllow {
		return raw && r.coversPlainPath(stripped)
	}
	return raw || r.coversPlainPath(stripped)
}

func (r compiledAccessRule) coversPlainPath(path string) bool {
	if r.AnyPath {
		return true
	}
	segments := strings.Split(strings.Trim(path, "/"), "/")
	if len(segments) == 1 && segments[0] == "" {
		segments = nil
	}
	return slices.ContainsFunc(r.Patterns, func(pattern []string) bool {
		return accessRulePathMatches(pattern, segments, r.Action != domain.AccessRuleAllow)
	})
}

// accessRulePathMatches includes everything below, unless the pattern ends in $.
func accessRulePathMatches(pattern, segments []string, foldCase bool) bool {
	if last := len(pattern) - 1; last >= 0 && pattern[last] == "$" {
		if len(segments) != last {
			return false
		}
		pattern = pattern[:last]
	}
	if len(segments) < len(pattern) {
		return false
	}
	for i, part := range pattern {
		switch {
		case part == "*":
		case foldCase && strings.EqualFold(part, segments[i]):
		case part == segments[i]:
		default:
			return false
		}
	}
	return true
}

// matchAccessRule returns the first rule that matches. Without the country
// database a rule may be undecided. One that lets people in is passed over then,
// at any other the request has to be refused.
func matchAccessRule(checker limits.Checker, rules []compiledAccessRule, request ruleRequest) (rule *compiledAccessRule, undecided bool) {
	for i := range rules {
		switch rules[i].matches(checker, request) {
		case yes:
			return &rules[i], false
		case unsure:
			if rules[i].Action != domain.AccessRuleAllow && !checker.GeoIPFailOpen {
				return &rules[i], true
			}
		}
	}
	return nil, false
}

// RuleMatch is the rule that decides about a request.
type RuleMatch struct {
	Index  int
	Name   string
	Action string
	// Group is the service group the rule comes from, if it is not the own.
	Group string
	// Undecided rules need the country database, which is missing.
	Undecided bool
}

func MatchServiceRule(checker limits.Checker, service domain.Service, addr netip.Addr, method, path string) (RuleMatch, bool) {
	_, group := access.Of(service)
	rules, err := compileServiceRules(service, service.AccessRules, group)
	if err != nil {
		return RuleMatch{}, false
	}
	rule, undecided := matchAccessRule(checker, rules, ruleRequest{Addr: addr, Path: path, Methods: []string{strings.ToUpper(method)}})
	if rule == nil {
		return RuleMatch{}, false
	}
	return RuleMatch{Index: rule.Index, Name: rule.Name, Action: rule.Action, Group: rule.Group, Undecided: undecided}, true
}

// EffectiveRulesForService are the own rules and those of the service group the
// service takes its access from.
func EffectiveRulesForService(service domain.Service) []domain.AccessRule {
	_, group := access.Of(service)
	rules := slices.Clone(service.AccessRules)
	if group != nil {
		rules = append(rules, group.AccessRules...)
	}
	for i := range rules {
		rules[i].Action = ruleActionFor(service, rules[i].Action)
	}
	return rules
}

// ValidateAccessRules refuses rules the proxy could not work with.
func ValidateAccessRules(rules []domain.AccessRule) error {
	_, err := compileAccessRules(rules)
	return err
}

// NormalizeRuleSource writes a source the way the dashboard expects it.
func NormalizeRuleSource(value string) string {
	body, negated := strings.CutPrefix(strings.TrimSpace(value), "!")
	source, err := parseRuleSource(strings.TrimSpace(body))
	if err != nil || source.country == "" && source.asn == 0 {
		return value
	}
	if negated {
		return "!" + source.String()
	}
	return source.String()
}
