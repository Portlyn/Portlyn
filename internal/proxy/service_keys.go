package proxy

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

const (
	serviceKeyHeader = "X-Portlyn-Key"
	serviceKeyParam  = "portlyn_key"
)

type sentKey struct {
	value     string
	inAddress bool
	inCookie  bool
}

// takeServiceKey removes every key from the request, whether it counts or not.
// Neither the app nor the sign-in page may get to see one.
func takeServiceKey(r *http.Request, serviceID uint) sentKey {
	inHeader := strings.TrimSpace(r.Header.Get(serviceKeyHeader))
	r.Header.Del(serviceKeyHeader)

	inAuthorization := ""
	if values := r.Header.Values("Authorization"); len(values) > 0 {
		kept := slices.DeleteFunc(slices.Clone(values), func(value string) bool {
			key := keyInAuthorization(value)
			if inAuthorization == "" {
				inAuthorization = key
			}
			return key != ""
		})
		if len(kept) == 0 {
			r.Header.Del("Authorization")
		} else {
			r.Header["Authorization"] = kept
		}
	}

	inAddress := takeKeyFromQuery(r.URL)
	if strings.Contains(r.Header.Get("Referer"), serviceKeyParam+"=") {
		r.Header.Del("Referer")
	}

	switch {
	case inHeader != "":
		return sentKey{value: inHeader}
	case inAuthorization != "":
		return sentKey{value: inAuthorization}
	case inAddress != "":
		return sentKey{value: inAddress, inAddress: true}
	}
	return sentKey{value: auth.ServiceKeyFromCookie(r, serviceID), inCookie: true}
}

func keyInAuthorization(value string) string {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(value), " ")
	rest = strings.TrimSpace(rest)
	if strings.EqualFold(scheme, "Basic") {
		decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(rest, "="))
		if err != nil {
			return ""
		}
		user, password, _ := strings.Cut(string(decoded), ":")
		for _, part := range []string{password, user} {
			if auth.LooksLikeServiceKey(part) {
				return strings.TrimSpace(part)
			}
		}
		return ""
	}
	for _, part := range []string{rest, scheme} {
		if auth.LooksLikeServiceKey(part) {
			return part
		}
	}
	return ""
}

// takeKeyFromQuery leaves the other parameters exactly as they were sent.
func takeKeyFromQuery(target *url.URL) string {
	if target.RawQuery == "" {
		return ""
	}
	key := ""
	kept := slices.DeleteFunc(strings.Split(target.RawQuery, "&"), func(part string) bool {
		rawName, rawValue, _ := strings.Cut(part, "=")
		if name, err := url.QueryUnescape(rawName); err != nil || name != serviceKeyParam {
			return false
		}
		if value, err := url.QueryUnescape(rawValue); err == nil && key == "" {
			key = strings.TrimSpace(value)
		}
		return true
	})
	target.RawQuery = strings.Join(kept, "&")
	return key
}

// openWithKey notes the key in the route when it opens the service. An outcome
// means that the request is answered. In a browser a wrong key leads to the
// normal sign-in.
func (m *Manager) openWithKey(w http.ResponseWriter, r *http.Request, route *Route, sent sentKey, path string) (outcome, reason string) {
	if sent.value == "" || m.auth == nil || route.openToAll() {
		return "", ""
	}
	key, err := m.auth.CheckServiceKey(r.Context(), sent.value, route.ServiceID, m.authoritativeClientIP(r))
	refusal := keyRefusal{status: http.StatusUnauthorized, code: "invalid_key", message: "this key does not open this service"}
	switch {
	case errors.Is(err, auth.ErrRateLimited):
		refusal = keyRefusal{status: http.StatusTooManyRequests, code: "too_many_wrong_keys", message: "too many wrong keys, try again later"}
	case errors.Is(err, auth.ErrServiceKeyExpired):
		refusal = keyRefusal{status: http.StatusUnauthorized, code: "expired_key", message: "this key has expired"}
	case errors.Is(err, auth.ErrInvalidToken):
	case err != nil:
		// An app that is told 401 here would throw a good key away.
		refusal = keyRefusal{status: http.StatusServiceUnavailable, code: "key_unchecked", message: "the key cannot be checked right now"}
	case (sent.inAddress || sent.inCookie) && !key.InAddress:
		refusal = keyRefusal{status: http.StatusForbidden, code: "key_in_address", message: "this key may not be sent in the address"}
	case !keyCovers(*key, r, path):
		refusal = keyRefusal{status: http.StatusForbidden, code: "key_scope", message: "this key is not valid for this path or method"}
	default:
		route.OpenedByKey = key
		if sent.inAddress && r.Method == http.MethodGet && wantsHTML(r) {
			auth.SetServiceKeyCookie(w, key, sent.value, m.forwardedProto(r) == "https")
			w.Header().Set("Cache-Control", "no-store")
			redirectToReturnPath(w, r, m.requestURL(r))
			return "service_key", "service_key"
		}
		return "", ""
	}
	if sent.inCookie || wantsHTML(r) {
		return "", ""
	}
	writeProxyError(w, refusal.status, refusal.code, refusal.message)
	return "denied", refusal.code
}

type keyRefusal struct {
	status        int
	code, message string
}

// openToAll is true where nobody has to sign in, so a key is not looked at.
func (r Route) openToAll() bool {
	mode := r.EffectivePolicy.AccessMode
	return (mode == "" || mode == domain.AccessModePublic) && normalizedAccessMethod(r.EffectiveMethod) == domain.AccessMethodSession
}

func keyCovers(key domain.ServiceKey, r *http.Request, path string) bool {
	if len(key.Methods) > 0 {
		for _, method := range methodsOf(r) {
			if !slices.Contains(key.Methods, method) {
				return false
			}
		}
	}
	if len(key.Paths) == 0 {
		return true
	}
	rule := compiledAccessRule{Action: domain.AccessRuleAllow}
	for _, raw := range key.Paths {
		if pattern, ok := compileAccessRulePath(raw); ok {
			rule.Patterns = append(rule.Patterns, pattern)
		}
	}
	return matchAccessRule([]compiledAccessRule{rule}, netip.Addr{}, path) != nil
}

// methodsOf also names the method an app may take from a header. A WebSocket
// carries anything, so it counts as writing.
func methodsOf(r *http.Request) []string {
	methods := []string{r.Method}
	if r.Header.Get("Upgrade") != "" {
		methods = append(methods, http.MethodPost)
	}
	for name, values := range r.Header {
		normalized := http.CanonicalHeaderKey(strings.ReplaceAll(name, "_", "-"))
		if !slices.Contains(methodOverrideHeaders, normalized) {
			continue
		}
		for _, value := range values {
			methods = append(methods, strings.ToUpper(strings.TrimSpace(value)))
		}
	}
	return methods
}
