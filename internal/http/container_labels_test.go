package http

import (
	"strings"
	"testing"

	"portlyn/internal/domain"
)

func tcpPort(host string, port, inside int) domain.ContainerPort {
	return domain.ContainerPort{Protocol: "tcp", Host: host, Port: port, ContainerPort: inside}
}

func TestContainerLabels(t *testing.T) {
	domains := []domain.Domain{{ID: 1, Name: "example.com"}, {ID: 2, Name: "home.example.com"}}
	one := []domain.ContainerPort{tcpPort("127.0.0.1", 18096, 8096)}
	two := append([]domain.ContainerPort{tcpPort("127.0.0.1", 9000, 9000)}, one...)
	cases := []struct {
		name    string
		labels  map[string]string
		ports   []domain.ContainerPort
		problem string
		want    labelledService
	}{
		{"defaults to accounts", map[string]string{"host": "media.example.com"}, one, "", labelledService{name: "app", domainID: 1, subdomain: "media", port: 8096, targetURL: "http://127.0.0.1:18096", access: "account"}},
		{"longest domain wins", map[string]string{"host": "Media.Home.example.com", "access": "public", "name": "Movies"}, one, "", labelledService{name: "Movies", domainID: 2, subdomain: "media", port: 8096, targetURL: "http://127.0.0.1:18096", access: "public"}},
		{"chosen port", map[string]string{"host": "example.com", "port": "9000", "scheme": "https"}, two, "", labelledService{name: "app", domainID: 1, port: 9000, targetURL: "https://127.0.0.1:9000", access: "account"}},
		{"no host", nil, one, "portlyn.host is missing", labelledService{}},
		{"foreign domain", map[string]string{"host": "media.badexample.com"}, one, "does not belong", labelledService{}},
		{"wildcard", map[string]string{"host": "*.example.com"}, one, "not a host name", labelledService{}},
		{"the dashboard", map[string]string{"host": "hub.example.com"}, one, "address of the dashboard", labelledService{}},
		{"pin", map[string]string{"host": "a.example.com", "access": "pin"}, one, "must be public or account", labelledService{}},
		{"misspelt label", map[string]string{"host": "a.example.com", "acess": "public"}, one, "portlyn.acess is not known", labelledService{}},
		{"several ports", map[string]string{"host": "a.example.com"}, two, "several ports", labelledService{}},
		{"bad port", map[string]string{"host": "a.example.com", "port": "http"}, one, "not a port number", labelledService{}},
		{"unpublished port", map[string]string{"host": "a.example.com", "port": "81"}, one, "cannot be reached", labelledService{}},
		{"cut off value", map[string]string{"host": strings.Repeat("a", 256)}, one, "too long", labelledService{}},
		{"metadata address", map[string]string{"host": "a.example.com"}, []domain.ContainerPort{tcpPort("169.254.169.254", 80, 80)}, "blocked", labelledService{}},
	}
	for _, c := range cases {
		labels := map[string]string{"enable": "true"}
		for key, value := range c.labels {
			labels[key] = value
		}
		got, err := readContainerLabels(domain.Container{Name: "app", Labels: labels, Ports: c.ports}, domains, "hub.example.com")
		if c.problem != "" {
			if err == nil || !strings.Contains(err.Error(), c.problem) {
				t.Errorf("%s: got %v, want %q", c.name, err, c.problem)
			}
			continue
		}
		if err != nil || got.name != c.want.name || got.domainID != c.want.domainID || got.subdomain != c.want.subdomain || got.port != c.want.port || got.targetURL != c.want.targetURL || got.access != c.want.access {
			t.Errorf("%s: got %+v, %v", c.name, got, err)
		}
	}
}

func TestLeadsTo(t *testing.T) {
	for target, want := range map[string]bool{
		"http://localhost:8080/app": true, "http://[::1]:8080": true, "http://127.0.0.1:8081": false, "http://192.168.1.5:8080": false,
	} {
		if leadsTo(target, tcpPort("127.0.0.1", 8080, 80)) != want {
			t.Errorf("%s: want %v", target, want)
		}
	}
	if !leadsTo("http://jellyfin", tcpPort("jellyfin", 80, 80)) {
		t.Error("the default port must count")
	}
}
