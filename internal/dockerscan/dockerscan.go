// Package dockerscan lists running containers and the addresses under which
// this process can reach them. It only reads the container list and passes on
// nothing but names, images, ports and the portlyn.* labels.
package dockerscan

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
)

const (
	EnvHost       = "PORTLYN_DOCKER_HOST"
	labelPrefix   = "portlyn."
	maxContainers = 300
	maxPorts      = 50
	maxLabels     = 20
	maxName       = 255
	maxImage      = 512
	maxResponse   = 16 << 20
)

type Scanner struct {
	client   *http.Client
	base     string
	host     string
	hostname string
	// routed is set when this machine can reach the addresses of containers.
	routed bool
}

// Open uses the socket from the environment or the one of a local Docker or
// Podman. It returns nil when there is none that this process may use.
func Open() (*Scanner, error) {
	raw := strings.TrimSpace(os.Getenv(EnvHost))
	switch raw {
	case "off":
		return nil, nil
	case "":
		for _, path := range localSockets(os.Getenv("XDG_RUNTIME_DIR")) {
			if answers(path) {
				return New("unix://" + path)
			}
		}
		return nil, nil
	default:
		return New(raw)
	}
}

func localSockets(runtimeDir string) []string {
	paths := []string{"/var/run/docker.sock", "/run/podman/podman.sock"}
	if runtimeDir != "" {
		paths = append(paths, runtimeDir+"/docker.sock", runtimeDir+"/podman/podman.sock")
	}
	return paths
}

func answers(path string) bool {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// rootful tells whether the containers behind a socket share a network with
// this machine. Without root they have one of their own.
func rootful(path string) bool {
	return runtime.GOOS == "linux" && !strings.HasPrefix(path, "/run/user/") &&
		(strings.HasPrefix(path, "/run/") || strings.HasPrefix(path, "/var/run/"))
}

func New(raw string) (*Scanner, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", EnvHost, err)
	}
	hostname, _ := os.Hostname()
	scanner := &Scanner{host: "127.0.0.1", hostname: hostname}
	transport := &http.Transport{MaxIdleConns: 1, IdleConnTimeout: 30 * time.Second}
	switch parsed.Scheme {
	case "unix":
		path := parsed.Path
		if path == "" {
			return nil, fmt.Errorf("%s: missing socket path", EnvHost)
		}
		scanner.base = "http://docker"
		scanner.routed = rootful(path)
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		}
	case "tcp", "http":
		if parsed.Host == "" {
			return nil, fmt.Errorf("%s: missing host", EnvHost)
		}
		scanner.base = "http://" + parsed.Host
		if name := parsed.Hostname(); isLocalName(name) {
			scanner.routed = runtime.GOOS == "linux"
		} else {
			scanner.host = name
		}
	default:
		return nil, fmt.Errorf("%s: use unix:///path or tcp://host:port", EnvHost)
	}
	scanner.client = &http.Client{Transport: transport, Timeout: 10 * time.Second}
	return scanner, nil
}

func isLocalName(name string) bool {
	if name == "localhost" {
		return true
	}
	ip := net.ParseIP(name)
	return ip != nil && ip.IsLoopback()
}

type apiContainer struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	Labels map[string]string `json:"Labels"`
	Ports  []struct {
		IP          string `json:"IP"`
		PrivatePort int    `json:"PrivatePort"`
		PublicPort  int    `json:"PublicPort"`
		Type        string `json:"Type"`
	} `json:"Ports"`
	HostConfig struct {
		NetworkMode string `json:"NetworkMode"`
	} `json:"HostConfig"`
	NetworkSettings struct {
		Networks map[string]struct {
			Gateway   string `json:"Gateway"`
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
	} `json:"NetworkSettings"`
}

func (c apiContainer) name() string {
	for _, name := range c.Names {
		if name = strings.TrimPrefix(name, "/"); name != "" && !strings.Contains(name, "/") {
			return name
		}
	}
	return ""
}

func (s *Scanner) Scan(ctx context.Context) ([]domain.Container, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/containers/json", nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, explain(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("docker answered %s", resp.Status)
	}
	var items []apiContainer
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&items); err != nil {
		return nil, errors.New("docker sent an unreadable answer")
	}
	return s.convert(items), nil
}

func explain(err error) error {
	switch {
	case errors.Is(err, os.ErrPermission):
		return errors.New("no permission to use the docker socket")
	case errors.Is(err, os.ErrNotExist):
		return errors.New("docker socket not found")
	default:
		return errors.New("docker is not reachable")
	}
}

func (s *Scanner) convert(items []apiContainer) []domain.Container {
	view := s.viewpoint(items)
	out := make([]domain.Container, 0, len(items))
	for _, item := range items {
		name := item.name()
		if name == "" || len(name) > maxName || item.ID == view.selfID || isPortlyn(item.Image) {
			continue
		}
		out = append(out, domain.Container{
			Name:   name,
			Image:  item.Image[:min(len(item.Image), maxImage)],
			Labels: ownLabels(item.Labels),
			Ports:  view.ports(item, name),
		})
	}
	// Those with labels come first, so they are the last ones to be cut off.
	slices.SortFunc(out, func(a, b domain.Container) int {
		return cmp.Or(cmp.Compare(min(len(b.Labels), 1), min(len(a.Labels), 1)), cmp.Compare(a.Name, b.Name))
	})
	return out[:min(len(out), maxContainers)]
}

func isPortlyn(image string) bool {
	return strings.HasPrefix(image, "ghcr.io/portlyn/portlyn")
}

func ownLabels(labels map[string]string) map[string]string {
	keys := make([]string, 0)
	for key := range labels {
		if strings.HasPrefix(key, labelPrefix) && len(key) <= maxName {
			keys = append(keys, key)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	slices.Sort(keys)
	out := make(map[string]string, len(keys))
	for _, key := range keys[:min(len(keys), maxLabels)] {
		value := strings.TrimSpace(labels[key])
		// One more than allowed, so that the hub refuses the value instead of
		// using half of it.
		out[strings.TrimPrefix(key, labelPrefix)] = value[:min(len(value), maxName+1)]
	}
	return out
}

type viewpoint struct {
	selfID   string
	host     string
	networks map[string]struct{}
	gateway  string
	routed   bool
}

// The default networks of Docker and Podman have no name resolution.
func isNameless(network string) bool {
	return network == "bridge" || network == "podman"
}

func (c apiContainer) networks() []string {
	names := make([]string, 0, len(c.NetworkSettings.Networks))
	for name := range c.NetworkSettings.Networks {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// viewpoint finds out whether this process runs in one of the listed
// containers. From inside, neighbours are reached by name on a shared network
// and published ports through the gateway instead of localhost.
func (s *Scanner) viewpoint(items []apiContainer) viewpoint {
	view := viewpoint{host: s.host, routed: s.routed}
	if len(s.hostname) < 12 {
		return view
	}
	for _, item := range items {
		if !strings.HasPrefix(item.ID, s.hostname) {
			continue
		}
		view.selfID = item.ID
		if item.HostConfig.NetworkMode == "host" {
			return view
		}
		view.host, view.routed = "", false
		view.networks = make(map[string]struct{})
		for _, name := range item.networks() {
			view.networks[name] = struct{}{}
			if view.gateway == "" {
				view.gateway = item.NetworkSettings.Networks[name].Gateway
			}
		}
		return view
	}
	return view
}

func (v viewpoint) inside() bool { return v.networks != nil }

// direct is the address of the container itself, empty when it is out of reach.
func (v viewpoint) direct(item apiContainer, name string) string {
	address := ""
	for _, network := range item.networks() {
		if v.inside() {
			if _, shared := v.networks[network]; !shared {
				continue
			}
			if !isNameless(network) {
				return name
			}
		} else if !v.routed {
			return ""
		}
		if address == "" {
			address = item.NetworkSettings.Networks[network].IPAddress
		}
	}
	return address
}

func (v viewpoint) ports(item apiContainer, name string) []domain.ContainerPort {
	wanted, _ := strconv.Atoi(strings.TrimSpace(item.Labels[labelPrefix+"port"]))
	if wanted < 1 || wanted > 65535 {
		wanted = 0
	}
	direct := v.direct(item, name)
	seen := make(map[string]struct{})
	out := make([]domain.ContainerPort, 0, len(item.Ports))
	add := func(protocol, host string, port, containerPort int) {
		key := protocol + strconv.Itoa(containerPort)
		if _, dup := seen[key]; dup || host == "" || (wanted != 0 && containerPort != wanted) {
			return
		}
		seen[key] = struct{}{}
		out = append(out, domain.ContainerPort{Protocol: protocol, Host: host, Port: port, ContainerPort: containerPort})
	}
	for _, port := range item.Ports {
		if port.Type != domain.PortProtocolTCP && port.Type != domain.PortProtocolUDP {
			continue
		}
		switch {
		case v.inside() && direct != "":
			add(port.Type, direct, port.PrivatePort, port.PrivatePort)
		case port.PublicPort > 0:
			add(port.Type, v.published(port.IP), port.PublicPort, port.PrivatePort)
		default:
			add(port.Type, direct, port.PrivatePort, port.PrivatePort)
		}
	}
	if wanted != 0 && len(out) == 0 {
		if item.HostConfig.NetworkMode == "host" {
			direct = v.published("")
		}
		add(domain.PortProtocolTCP, direct, wanted, wanted)
	}
	slices.SortFunc(out, func(a, b domain.ContainerPort) int {
		return cmp.Or(cmp.Compare(a.Protocol, b.Protocol), cmp.Compare(a.ContainerPort, b.ContainerPort))
	})
	return out[:min(len(out), maxPorts)]
}

func (v viewpoint) published(address string) string {
	ip := net.ParseIP(address)
	switch {
	case ip == nil || ip.IsUnspecified():
		if v.inside() {
			return v.gateway
		}
		return v.host
	case ip.IsLoopback():
		// Bound to the loopback of the docker host only.
		if v.inside() || !isLocalName(v.host) {
			return ""
		}
		return v.host
	default:
		return address
	}
}
