package http

import (
	"errors"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

func jellyfin(host string, labels map[string]string) domain.Container {
	return domain.Container{Name: "jellyfin", Labels: labels, Ports: []domain.ContainerPort{{Protocol: "tcp", Host: host, Port: 8096, ContainerPort: 8096}}}
}

func (h *containerHub) serviceNamed(name string) domain.Service {
	h.t.Helper()
	services, err := h.services.List(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	for _, service := range services {
		if service.Name == name {
			return service
		}
	}
	h.t.Fatalf("no service %s", name)
	return domain.Service{}
}

func TestSetupLeavesServicesOfLabelsAlone(t *testing.T) {
	h := newContainerHub(t)
	h.allow(true)
	h.report(jellyfin("172.18.0.5", map[string]string{"enable": "true", "host": "films.example.com", "name": "Films"}))
	service := h.serviceNamed("Films")

	exported := exportSetup(t, h.Server)
	if strings.Contains(exported, "Films") || !strings.Contains(exported, "docker_labels: true") {
		t.Fatalf("export:\n%s", exported)
	}
	if _, err := h.ExportSetup(t.Context(), service.ID); !errors.Is(err, errSetByLabels) {
		t.Fatalf("export of one service: %v", err)
	}
	const mine = `
services:
  - name: Films
    domain: example.com
    subdomain: mine
    target_url: http://10.0.0.5
`
	result := applySetup(t, h.Server, mine, SetupOptions{Prune: true})
	if len(result.Changes) != 1 || result.Changes[0].Action != setupCreate {
		t.Fatalf("changes:\n%s", setupWords(result))
	}
	if kept, err := h.services.GetByID(t.Context(), service.ID); err != nil || kept.TargetURL != service.TargetURL {
		t.Fatalf("the service of the labels: %+v, %v", kept, err)
	}
	_, err := h.ApplySetup(t.Context(), parseSetup(t, strings.Replace(mine, "mine", "films", 1)), SetupOptions{})
	if err == nil || !strings.Contains(err.Error(), errSetByLabels.Error()) {
		t.Fatalf("a file took the address of the labels: %v", err)
	}
}

func TestAServiceFromAFileFollowsItsContainer(t *testing.T) {
	h := newContainerHub(t)
	file := SetupOptions{File: "portlyn.yaml"}
	const text = `
services:
  - name: Films
    domain: example.com
    subdomain: films
    target_url: http://172.18.0.5:8096/web
    node: nas
    container: { name: jellyfin, port: 8096 }
`
	at := func(address string) {
		t.Helper()
		if got := h.serviceNamed("Films"); got.TargetURL != address || !got.Enabled {
			t.Fatalf("the service leads to %s (enabled %v), not to %s", got.TargetURL, got.Enabled, address)
		}
	}
	applySetup(t, h.Server, text, file)
	at("http://172.18.0.5:8096/web")
	h.report(jellyfin("172.18.0.9", nil))
	at("http://172.18.0.9:8096/web")
	if again := applySetup(t, h.Server, text, file); len(again.Changes) != 0 {
		t.Fatalf("the file moved it back:\n%s", setupWords(again))
	}

	// The container of a file without one is kept, everything else is not.
	loose := strings.Replace(strings.Replace(text, "    container: { name: jellyfin, port: 8096 }\n", "", 1), "/web", "/tv", 1)
	result := applySetup(t, h.Server, loose, file)
	at("http://172.18.0.9:8096/tv")
	if len(result.Notes) != 1 || !strings.Contains(result.Notes[0], "follows the container jellyfin") {
		t.Fatalf("notes: %v", result.Notes)
	}
	h.report(jellyfin("172.18.0.10", nil))
	at("http://172.18.0.10:8096/tv")

	// A pause because of the container is not for the file to end.
	h.report(domain.Container{Name: "other", Ports: jellyfin("172.18.0.10", nil).Ports})
	if h.serviceNamed("Films").Enabled {
		t.Fatal("another container has the address and the service is still open")
	}
	if exported := exportSetup(t, h.Server); strings.Contains(exported, "enabled: false") || !strings.Contains(exported, "name: jellyfin") {
		t.Fatalf("export:\n%s", exported)
	}
	applySetup(t, h.Server, loose, file)
	if h.serviceNamed("Films").Enabled {
		t.Fatal("the file opened the service again")
	}
	h.report(jellyfin("172.18.0.11", nil))
	at("http://172.18.0.11:8096/tv")

	applySetup(t, h.Server, strings.Replace(text, "{ name: jellyfin, port: 8096 }", "{}", 1), file)
	at("http://172.18.0.5:8096/web")
	h.report(jellyfin("172.18.0.12", nil))
	at("http://172.18.0.5:8096/web")
}
