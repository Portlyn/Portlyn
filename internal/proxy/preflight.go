package proxy

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"portlyn/internal/domain"
)

type preflightKey struct{}

// asPreflight marks a request that reaches the app without a sign-in.
func asPreflight(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), preflightKey{}, true))
}

func isMarkedPreflight(r *http.Request) bool {
	return r != nil && r.Context().Value(preflightKey{}) != nil
}

// answersPreflight is false where nothing but Portlyn would answer. A redirect
// would tell strangers where it leads.
func answersPreflight(route Route) bool {
	return route.Service.Delivery.Redirect == nil && !route.Service.IsTerminal()
}

func openToEverybody(route Route) bool {
	return opensWithoutSignIn(route) && route.clientCertDemand() == ""
}

// opensWithoutSignIn may still ask for a device certificate.
func opensWithoutSignIn(route Route) bool {
	mode := route.EffectivePolicy.AccessMode
	return (mode == "" || mode == domain.AccessModePublic) && normalizedAccessMethod(route.EffectiveMethod) == domain.AccessMethodSession
}

var methodOverrideHeaders = []string{"x-http-method", "x-http-method-override", "x-method-override"}

// dashed is the name an app may see: many servers read an underscore as a dash.
func dashed(header string) string {
	return strings.ReplaceAll(strings.ToLower(header), "_", "-")
}

// isCORSPreflight only accepts what a browser sends by itself: a preflight has
// neither a body nor a cookie, and it names other headers instead of using them.
func isCORSPreflight(r *http.Request) bool {
	if r.Method != http.MethodOptions || r.ContentLength != 0 || r.Header.Get("Origin") == "" || r.Header.Get("Access-Control-Request-Method") == "" {
		return false
	}
	for name := range r.Header {
		if name = dashed(name); name == "authorization" || name == "cookie" || name == "upgrade" || slices.Contains(methodOverrideHeaders, name) {
			return false
		}
	}
	return true
}

// keepPreflightAnswer drops everything a browser does not read from a preflight.
// Apps that ignore the method answer with the page itself.
func keepPreflightAnswer(resp *http.Response) {
	_ = resp.Body.Close()
	resp.Body, resp.ContentLength, resp.Trailer = http.NoBody, 0, nil
	for name := range resp.Header {
		if !strings.HasPrefix(name, "Access-Control-") && name != "Allow" && name != "Vary" {
			delete(resp.Header, name)
		}
	}
}
