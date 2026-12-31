package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestURLIgnoresSpoofedForwardedProto(t *testing.T) {
	manager := NewManager(nil, nil, nil, nil, nil, nil, nil, ManagerOptions{})
	req := httptest.NewRequest(http.MethodGet, "http://app.example.com/private", nil)
	req.RemoteAddr = "203.0.113.10:12345"
	req.Header.Set("X-Forwarded-Proto", "https")

	if got := manager.requestURL(req); got != "http://app.example.com/private" {
		t.Fatalf("expected spoofed proto to be ignored, got %q", got)
	}
}

func TestRequestURLTrustsForwardedProtoFromConfiguredProxy(t *testing.T) {
	manager := NewManager(nil, nil, nil, nil, nil, nil, nil, ManagerOptions{TrustedProxyCIDRs: []string{"10.0.0.0/8"}})
	req := httptest.NewRequest(http.MethodGet, "http://app.example.com/private", nil)
	req.RemoteAddr = "10.1.2.3:12345"
	req.Header.Set("X-Forwarded-Proto", "https")

	if got := manager.requestURL(req); got != "https://app.example.com/private" {
		t.Fatalf("expected trusted forwarded proto, got %q", got)
	}
}

func TestClientAddressCannotBeInventedBehindATrustedProxy(t *testing.T) {
	manager := NewManager(nil, nil, nil, nil, nil, nil, nil, ManagerOptions{TrustedProxyCIDRs: []string{"10.0.0.0/8"}})
	for name, tc := range map[string]struct {
		lines []string
		want  string
	}{
		"proxy adds to the line":    {[]string{"192.0.2.1, 203.0.113.7"}, "203.0.113.7"},
		"proxy adds its own line":   {[]string{"192.0.2.1", "203.0.113.7"}, "203.0.113.7"},
		"proxy adds the port":       {[]string{"192.0.2.1, 203.0.113.7:4711"}, "203.0.113.7"},
		"proxy adds port and IPv6":  {[]string{"192.0.2.1, [2001:db8::7]:4711"}, "2001:db8::7"},
		"proxy does not know it":    {[]string{"192.0.2.1, unknown"}, "10.1.2.3"},
		"another proxy, mapped":     {[]string{"203.0.113.7, ::ffff:10.9.9.9"}, "203.0.113.7"},
		"another proxy in the line": {[]string{"192.0.2.1", "203.0.113.7, 10.9.9.9"}, "203.0.113.7"},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://app.example.com/", nil)
		req.RemoteAddr = "10.1.2.3:12345"
		req.Header["X-Forwarded-For"] = tc.lines
		if got := manager.authoritativeClientIP(req); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}
