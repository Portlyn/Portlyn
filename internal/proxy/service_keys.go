package proxy

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"portlyn/internal/access"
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
	if from, err := url.Parse(r.Header.Get("Referer")); err != nil || takeKeyFromQuery(from) != "" {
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
	if user, password, ok := basicCredentials(value); ok {
		for _, part := range []string{password, user} {
			if auth.LooksLikeServiceKey(part) {
				return strings.TrimSpace(part)
			}
		}
		return ""
	}
	scheme, rest, _ := strings.Cut(strings.TrimSpace(value), " ")
	rest = strings.TrimSpace(rest)
	for _, part := range []string{rest, scheme} {
		if auth.LooksLikeServiceKey(part) {
			return part
		}
	}
	return ""
}

func basicCredentials(value string) (user, password string, ok bool) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(value), " ")
	if !strings.EqualFold(scheme, "Basic") {
		return "", "", false
	}
	decoded, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(strings.TrimSpace(rest), "="))
	if err != nil {
		return "", "", false
	}
	user, password, _ = strings.Cut(string(decoded), ":")
	return user, password, true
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

// checkKey notes the key in the route when it opens the service. When it is
// refused the request is answered already. In a browser a wrong key leads to the
// normal sign-in.
func (m *Manager) checkKey(w http.ResponseWriter, r *http.Request, route *Route, sent sentKey, path string) (answer access.KeyAnswer, outcome, reason string) {
	if sent.value == "" || m.auth == nil {
		return access.NoKey, "", ""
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
	default:
		if wrongUse := keyRefusalFor(*key, r, sent, path); wrongUse != nil {
			refusal = *wrongUse
			break
		}
		route.OpenedByKey = key
		if sent.inAddress && r.Method == http.MethodGet && wantsHTML(r) {
			auth.SetServiceKeyCookie(w, key, sent.value, m.forwardedProto(r) == "https")
			w.Header().Set("Cache-Control", "no-store")
			redirectToReturnPath(w, r, m.requestURL(r))
			return access.KeyRefused, "service_key", "service_key"
		}
		return access.KeyOpens, "", ""
	}
	if sent.inCookie || wantsHTML(r) {
		return access.NoKey, "", ""
	}
	writeProxyError(w, refusal.status, refusal.code, refusal.message)
	return access.KeyRefused, "denied", refusal.code
}

type keyRefusal struct {
	status        int
	code, message string
}

// keyRefusalFor is about a right key that does not count for this request.
func keyRefusalFor(key domain.ServiceKey, r *http.Request, sent sentKey, path string) *keyRefusal {
	switch {
	case (sent.inAddress || sent.inCookie) && !key.InAddress:
		return &keyRefusal{status: http.StatusForbidden, code: "key_in_address", message: "this key may not be sent in the address"}
	case !KeyCovers(key, requestMethods(r), path):
		return &keyRefusal{status: http.StatusForbidden, code: "key_scope", message: "this key is not valid for this path or method"}
	}
	return nil
}

// KeyCovers tells whether a key counts for a path and all methods a request may stand for.
func KeyCovers(key domain.ServiceKey, methods []string, path string) bool {
	if len(key.Methods) > 0 {
		for _, method := range methods {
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
	return rule.coversPath(path)
}
