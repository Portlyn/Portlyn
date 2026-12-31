package proxy

import (
	"testing"
)

func TestReturnPathStaysOnTheHost(t *testing.T) {
	tests := map[string]string{
		"/issues": "/issues",
		"https://gitea.example.com/a%2Fb/c?tab=1&q=x%20y": "/a%2Fb/c?tab=1&q=x%20y",
		"http://GITEA.example.com:8443/path#row-3":        "/path#row-3",
		"https://gitea.example.com":                       "/",
		"":                                                "/",
		"https://attacker.example.com/":                   "/",
		"//attacker.example.com/x":                        "/",
		"https://gitea.example.com//attacker.example/x":   "/attacker.example/x",
		"/\\attacker.example.com":                         "/%5Cattacker.example.com",
		"javascript:alert(1)":                             "/",
		"https://gitea.example.com/%0d%0aSet-Cookie:a=b":  "/%0d%0aSet-Cookie:a=b",
	}
	for input, want := range tests {
		if got := returnPath(input, "gitea.example.com:8443"); got != want {
			t.Errorf("returnPath(%q) = %q, want %q", input, got, want)
		}
	}
}
