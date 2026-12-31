package forwarded

import (
	"net/http"
	"testing"
)

func TestClientIP(t *testing.T) {
	trusted := []string{"10.0.0.0/8", "nonsense", "fd00::/8"}
	for name, test := range map[string]struct {
		header http.Header
		want   string
	}{
		"nothing":               {http.Header{}, "invalid IP"},
		"one proxy":             {http.Header{"X-Forwarded-For": {"192.0.2.1"}}, "192.0.2.1"},
		"two proxies":           {http.Header{"X-Forwarded-For": {"192.0.2.1, 10.0.0.4"}}, "192.0.2.1"},
		"made up by a visitor":  {http.Header{"X-Forwarded-For": {"127.0.0.1, 192.0.2.1"}}, "192.0.2.1"},
		"a second line":         {http.Header{"X-Forwarded-For": {"127.0.0.1", "192.0.2.1"}}, "192.0.2.1"},
		"with a port":           {http.Header{"X-Forwarded-For": {"[2001:db8::1]:4711"}}, "2001:db8::1"},
		"IPv4 written as IPv6":  {http.Header{"X-Forwarded-For": {"192.0.2.1, ::ffff:10.0.0.4"}}, "192.0.2.1"},
		"unreadable":            {http.Header{"X-Forwarded-For": {"127.0.0.1, unknown"}}, "invalid IP"},
		"only trusted ones":     {http.Header{"X-Forwarded-For": {"10.0.0.1, 10.0.0.2"}}, "invalid IP"},
		"the name of nginx":     {http.Header{"X-Real-Ip": {"192.0.2.7"}}, "192.0.2.7"},
		"both, the list counts": {http.Header{"X-Forwarded-For": {"192.0.2.1"}, "X-Real-Ip": {"192.0.2.7"}}, "192.0.2.1"},
	} {
		if addr, ok := ClientIP(test.header, trusted); addr.String() != test.want || ok != (test.want != "invalid IP") {
			t.Errorf("%s: %s, %v", name, addr, ok)
		}
	}
}
