package auth

import (
	"maps"
	"slices"
	"strings"

	"portlyn/internal/domain"
)

const (
	maxSeenClaims = 50
	maxSeenValues = 200
)

// claimValues reads a list from the claims. The path is a name, or names joined
// by dots for claims inside of claims.
func claimValues(claims map[string]any, path string) []string {
	if path == "" {
		return nil
	}
	current, ok := claims[path]
	if !ok {
		current = any(claims)
		for part := range strings.SplitSeq(path, ".") {
			object, isObject := current.(map[string]any)
			if !isObject {
				return nil
			}
			if current, ok = object[part]; !ok {
				return nil
			}
		}
	}
	return listOf(current)
}

func listOf(value any) []string {
	switch typed := value.(type) {
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := stringValue(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	case []string:
		return typed
	case map[string]any:
		// Zitadel writes roles as names of objects.
		names := slices.Sorted(maps.Keys(typed))
		for _, name := range names {
			if _, isObject := typed[name].(map[string]any); !isObject {
				return nil
			}
		}
		return names
	default:
		if value := stringValue(typed); value != "" {
			return []string{value}
		}
		return nil
	}
}

// valuesFor looks into both tokens, some providers only put roles into one of them.
func (i *Identity) valuesFor(path string) []string {
	return append(slices.Clone(claimValues(i.Claims, path)), claimValues(i.AccessClaims, path)...)
}

var protocolClaims = []string{"iss", "aud", "azp", "exp", "iat", "nbf", "jti", "nonce", "auth_time", "at_hash", "c_hash", "sid", "acr", "amr", "typ", "ver", "uti", "rh", "aio", "scope", "scp", "allowed-origins", "session_state"}

// ownClaims leaves out what only matters to the protocol.
func (i *Identity) ownClaims() map[string]any {
	own := map[string]any{}
	for _, claims := range []map[string]any{i.AccessClaims, i.Claims} {
		maps.Copy(own, claims)
	}
	for _, name := range protocolClaims {
		delete(own, name)
	}
	return own
}

// lists collects every claim that could stand for groups, by its path.
func (i *Identity) lists() domain.ClaimValues {
	found := domain.ClaimValues{}
	collectLists(i.ownClaims(), "", 0, found)
	return found
}

func collectLists(claims map[string]any, prefix string, depth int, found domain.ClaimValues) {
	for _, name := range slices.Sorted(maps.Keys(claims)) {
		path := prefix + name
		value := claims[name]
		if text, isText := value.(string); isText {
			lower := strings.ToLower(name)
			if !strings.Contains(lower, "role") && !strings.Contains(lower, "group") {
				continue
			}
			value = []any{text}
		}
		if values := listOf(value); len(values) > 0 && len(found) < maxSeenClaims {
			found[path] = values[:min(len(values), maxSeenValues)]
		}
		if object, isObject := value.(map[string]any); isObject && depth < 3 && !strings.Contains(name, ".") {
			collectLists(object, path+".", depth+1, found)
		}
	}
}

func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return ""
	}
}

func boolValue(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return typed == "true"
	default:
		return false
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
