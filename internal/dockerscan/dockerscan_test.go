package dockerscan

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

const agentID = "abcdef0123456789abcdef"

const listing = `[
 {"Id":"1111","Names":["/jellyfin"],"Image":"jellyfin/jellyfin:latest","Labels":{"portlyn.host":"Media.Example.com","portlyn.name":"Movies","secret.token":"hunter2"},
  "Ports":[{"IP":"0.0.0.0","PrivatePort":8096,"PublicPort":18096,"Type":"tcp"},{"IP":"::","PrivatePort":8096,"PublicPort":18096,"Type":"tcp"},{"PrivatePort":8920,"Type":"tcp"},{"IP":"0.0.0.0","PrivatePort":7359,"PublicPort":7359,"Type":"udp"}],
  "HostConfig":{"NetworkMode":"apps"},"NetworkSettings":{"Networks":{"apps":{"Gateway":"172.20.0.1","IPAddress":"172.20.0.5"}}}},
 {"Id":"2222","Names":["/db"],"Image":"postgres:17","Labels":{},"Ports":[{"IP":"127.0.0.1","PrivatePort":5432,"PublicPort":5432,"Type":"tcp"}],
  "HostConfig":{"NetworkMode":"other"},"NetworkSettings":{"Networks":{"other":{"Gateway":"172.21.0.1"}}}},
 {"Id":"3333","Names":["/plain"],"Image":"x","Ports":[{"PrivatePort":80,"Type":"tcp"}],"HostConfig":{"NetworkMode":"bridge"},"NetworkSettings":{"Networks":{"bridge":{"Gateway":"172.17.0.1","IPAddress":"172.17.0.4"}}}},
 {"Id":"4444","Names":["/homeassistant"],"Image":"ha","Labels":{"portlyn.port":"8123"},"Ports":[],"HostConfig":{"NetworkMode":"host"},"NetworkSettings":{"Networks":{"host":{}}}},
 {"Id":"5555","Names":["/lan"],"Image":"y","Ports":[{"IP":"192.168.1.5","PrivatePort":80,"PublicPort":8080,"Type":"tcp"}],"HostConfig":{"NetworkMode":"other"},"NetworkSettings":{"Networks":{"other":{}}}},
 {"Id":"` + agentID + `","Names":["/agent"],"Image":"custom-agent","Ports":[],"HostConfig":{"NetworkMode":"apps"},"NetworkSettings":{"Networks":{"apps":{"Gateway":"172.20.0.1"}}}}
]`

func scan(t *testing.T, scanner *Scanner) map[string]string {
	t.Helper()
	var items []apiContainer
	if err := json.Unmarshal([]byte(listing), &items); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, container := range scanner.convert(items) {
		parts := []string{}
		for _, port := range container.Ports {
			parts = append(parts, port.Protocol+"/"+net.JoinHostPort(port.Host, itoa(port.Port))+">"+itoa(port.ContainerPort))
		}
		out[container.Name] = strings.Join(parts, " ")
	}
	return out
}

func itoa(value int) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func check(t *testing.T, got, want map[string]string) {
	t.Helper()
	for name, ports := range want {
		if value, ok := got[name]; !ok || value != ports {
			t.Errorf("%s: got %q, want %q", name, value, ports)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAddressesFromTheHost(t *testing.T) {
	want := map[string]string{
		"jellyfin":      "tcp/127.0.0.1:18096>8096 udp/127.0.0.1:7359>7359",
		"db":            "tcp/127.0.0.1:5432>5432",
		"plain":         "",
		"homeassistant": "tcp/127.0.0.1:8123>8123",
		"lan":           "tcp/192.168.1.5:8080>80",
		"agent":         "",
	}
	check(t, scan(t, &Scanner{host: "127.0.0.1", hostname: "my-homeserver-01"}), want)

	want["jellyfin"] = "tcp/127.0.0.1:18096>8096 tcp/172.20.0.5:8920>8920 udp/127.0.0.1:7359>7359"
	want["plain"] = "tcp/172.17.0.4:80>80"
	check(t, scan(t, &Scanner{host: "127.0.0.1", hostname: "my-homeserver-01", routed: true}), want)
}

func TestAddressesFromInsideAContainer(t *testing.T) {
	inside := &Scanner{host: "127.0.0.1", hostname: agentID[:12], routed: true}
	want := map[string]string{
		"jellyfin":      "tcp/jellyfin:8096>8096 tcp/jellyfin:8920>8920 udp/jellyfin:7359>7359",
		"db":            "",
		"plain":         "",
		"homeassistant": "tcp/172.20.0.1:8123>8123",
		"lan":           "tcp/192.168.1.5:8080>80",
	}
	check(t, scan(t, inside), want)
}

func TestTheDefaultNetworkHasNoNames(t *testing.T) {
	view := viewpoint{networks: map[string]struct{}{"bridge": {}}}
	var item apiContainer
	if err := json.Unmarshal([]byte(`{"NetworkSettings":{"Networks":{"bridge":{"IPAddress":"172.17.0.4"}}}}`), &item); err != nil {
		t.Fatal(err)
	}
	if got := view.direct(item, "plain"); got != "172.17.0.4" {
		t.Fatalf("got %q", got)
	}
}

func TestOnlyRootfulSocketsHaveReachableAddresses(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip()
	}
	for path, want := range map[string]bool{"/var/run/docker.sock": true, "/run/podman/podman.sock": true, "/run/user/1000/docker.sock": false, "/home/me/.docker/desktop/docker.sock": false} {
		if rootful(path) != want {
			t.Errorf("%s: want %v", path, want)
		}
	}
}

func TestAProxyOnThisMachineIsNotARemoteHost(t *testing.T) {
	scanner, err := New("tcp://127.0.0.1:2375")
	if err != nil {
		t.Fatal(err)
	}
	if scanner.host != "127.0.0.1" || scanner.routed != (runtime.GOOS == "linux") {
		t.Fatalf("got %+v", scanner)
	}
}

func TestAddressesOfARemoteDockerHost(t *testing.T) {
	scanner, err := New("tcp://192.168.1.9:2375")
	if err != nil {
		t.Fatal(err)
	}
	scanner.hostname = "elsewhere-host"
	got := scan(t, scanner)
	if got["jellyfin"] != "tcp/192.168.1.9:18096>8096 udp/192.168.1.9:7359>7359" || got["db"] != "" || got["plain"] != "" {
		t.Fatalf("got %v", got)
	}
}

func TestLongLabelsAreNotCutToSomethingValid(t *testing.T) {
	labels := ownLabels(map[string]string{"portlyn.host": strings.Repeat("a", 400), "other": "x", "portlyn.port": " 80 "})
	if len(labels["host"]) != maxName+1 || labels["port"] != "80" || len(labels) != 2 {
		t.Fatalf("got %v", labels)
	}
}

func TestScanOverSocketDropsForeignLabels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/containers/json" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(listing))
	})}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	scanner, err := New("unix://" + path)
	if err != nil {
		t.Fatal(err)
	}
	items, err := scanner.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(items)
	if strings.Contains(string(raw), "hunter2") {
		t.Fatalf("foreign label leaked: %s", raw)
	}
	var movies domain.Container
	for _, item := range items {
		if item.Name == "jellyfin" {
			movies = item
		}
	}
	if movies.Labels["name"] != "Movies" || movies.Labels["host"] != "Media.Example.com" {
		t.Fatalf("labels not used: %+v", movies)
	}
}

func TestErrorsAreReadable(t *testing.T) {
	scanner, err := New("unix:///nonexistent/docker.sock")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scanner.Scan(context.Background()); err == nil || err.Error() != "docker socket not found" {
		t.Fatalf("got %v", err)
	}
	for _, raw := range []string{"ssh://host", "unix://", "tcp://"} {
		if _, err := New(raw); err == nil {
			t.Errorf("%s was accepted", raw)
		}
	}
}
