package http

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"portlyn/internal/domain"
)

const (
	labelAccessAccount = "account"
	labelAccessPublic  = "public"

	fixedName   = "name"
	fixedAccess = "access"
)

var (
	containerLabels = []string{"enable", "hide", "host", "port", "scheme", "access", "name"}
	containerHost   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

	errPortOutOfReach = errors.New("its port cannot be reached, publish it or share a network with Portlyn")
)

// labelledService is what the labels of one container ask for.
type labelledService struct {
	name      string
	domainID  uint
	subdomain string
	host      string
	port      int
	targetURL string
	access    string
	fixed     []string
}

func wantsService(container domain.Container) bool {
	value := strings.TrimSpace(container.Labels["enable"])
	return value != "" && !strings.EqualFold(value, "false")
}

func readContainerLabels(container domain.Container, domains []domain.Domain, ownHost string) (labelledService, error) {
	var out labelledService
	labels := make(map[string]string, len(container.Labels))
	for key, value := range container.Labels {
		if !slices.Contains(containerLabels, key) {
			return out, fmt.Errorf("the label portlyn.%s is not known", key)
		}
		if len(value) > 255 {
			return out, fmt.Errorf("portlyn.%s is too long", key)
		}
		labels[key] = strings.TrimSpace(value)
	}
	if !strings.EqualFold(labels["enable"], "true") {
		return out, errors.New("portlyn.enable must be true or false")
	}

	out.name = container.Name
	if name := labels["name"]; name != "" {
		out.name, out.fixed = name, append(out.fixed, fixedName)
	}
	if len([]rune(out.name)) < 2 {
		return out, errors.New("portlyn.name needs at least 2 characters")
	}
	out.access = labelAccessAccount
	if access := strings.ToLower(labels["access"]); access != "" {
		if access != labelAccessAccount && access != labelAccessPublic {
			return out, errors.New("portlyn.access must be public or account")
		}
		out.access, out.fixed = access, append(out.fixed, fixedAccess)
	}

	if err := out.readHost(strings.ToLower(labels["host"]), domains); err != nil {
		return out, err
	}
	if ownHost != "" && out.host == ownHost {
		return out, errors.New("portlyn.host is the address of the dashboard")
	}

	port, err := labelledPort(container, labels["port"])
	if err != nil {
		return out, err
	}
	scheme := strings.ToLower(labels["scheme"])
	if scheme == "" {
		scheme = "http"
	}
	if scheme != "http" && scheme != "https" {
		return out, errors.New("portlyn.scheme must be http or https")
	}
	out.port = port.ContainerPort
	out.targetURL = scheme + "://" + net.JoinHostPort(port.Host, strconv.Itoa(port.Port))
	return out, validateServiceTargetURL(out.targetURL)
}

func (l *labelledService) readHost(host string, domains []domain.Domain) error {
	if host == "" {
		return errors.New("portlyn.host is missing")
	}
	var best *domain.Domain
	for i := range domains {
		if (host == domains[i].Name || strings.HasSuffix(host, "."+domains[i].Name)) && (best == nil || len(domains[i].Name) > len(best.Name)) {
			best = &domains[i]
		}
	}
	if best == nil {
		return fmt.Errorf("%s does not belong to one of your domains", host)
	}
	subdomain, err := domain.NormalizeSubdomain(strings.TrimSuffix(strings.TrimSuffix(host, best.Name), "."))
	if err != nil || strings.Contains(subdomain, "*") {
		return errors.New("portlyn.host is not a host name")
	}
	l.host, l.domainID, l.subdomain = host, best.ID, subdomain
	return nil
}

func labelledPort(container domain.Container, label string) (domain.ContainerPort, error) {
	ports := make([]domain.ContainerPort, 0, len(container.Ports))
	for _, port := range container.Ports {
		if port.Protocol == domain.PortProtocolTCP {
			ports = append(ports, port)
		}
	}
	if label != "" {
		number, err := strconv.Atoi(label)
		if err != nil || number < 1 || number > 65535 {
			return domain.ContainerPort{}, errors.New("portlyn.port is not a port number")
		}
		for _, port := range ports {
			if port.ContainerPort == number {
				return port, nil
			}
		}
		return domain.ContainerPort{}, errPortOutOfReach
	}
	switch len(ports) {
	case 0:
		return domain.ContainerPort{}, errPortOutOfReach
	case 1:
		return ports[0], nil
	default:
		return domain.ContainerPort{}, errors.New("it has several ports, choose one with portlyn.port")
	}
}

func validContainerHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return containerHost.MatchString(host)
}

// leadsTo tells whether a target is the given port on the same machine.
func leadsTo(targetURL string, port domain.ContainerPort) bool {
	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || port.Protocol != domain.PortProtocolTCP {
		return false
	}
	number := parsed.Port()
	if number == "" {
		number = map[string]string{"http": "80", "https": "443"}[parsed.Scheme]
	}
	return number == strconv.Itoa(port.Port) && plainHost(parsed.Hostname()) == plainHost(port.Host)
}

func plainHost(host string) string {
	if addr, err := netip.ParseAddr(host); strings.EqualFold(host, "localhost") || (err == nil && addr.IsLoopback()) {
		return "localhost"
	}
	return strings.ToLower(host)
}
