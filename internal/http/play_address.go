package http

import (
	"context"
	"net"
	stdhttp "net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/games"
	"portlyn/internal/geoip"
)

const (
	nameCacheAge    = 5 * time.Minute
	nameFailureAge  = 30 * time.Second
	nameLookupTime  = 2 * time.Second
	maxPlayDomains  = 20
	cloudflareASN   = 13335
	playNamePrefix  = "play."
	defaultHubLocal = "localhost"
)

type nameLookup func(ctx context.Context, host string) ([]netip.Addr, error)

type nameEntry struct {
	addrs []netip.Addr
	until time.Time
}

// nameCache remembers where names lead to.
type nameCache struct {
	lookup nameLookup

	mu    sync.Mutex
	items map[string]nameEntry
}

// resolve looks up what it does not know yet, all at once.
func (c *nameCache) resolve(ctx context.Context, hosts []string) map[string][]netip.Addr {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), nameLookupTime)
	defer cancel()
	out := make(map[string][]netip.Addr, len(hosts))
	var missing []string
	c.mu.Lock()
	for _, host := range hosts {
		if entry, ok := c.items[host]; ok && time.Now().Before(entry.until) {
			out[host] = entry.addrs
		} else if !slices.Contains(missing, host) {
			missing = append(missing, host)
		}
	}
	c.mu.Unlock()

	var wait sync.WaitGroup
	var found sync.Mutex
	for _, host := range missing {
		wait.Go(func() {
			addrs, err := c.find(ctx, host)
			age := nameCacheAge
			if err != nil {
				age = nameFailureAge
			}
			c.mu.Lock()
			if c.items == nil || len(c.items) > 500 {
				c.items = make(map[string]nameEntry)
			}
			c.items[host] = nameEntry{addrs: addrs, until: time.Now().Add(age)}
			c.mu.Unlock()
			found.Lock()
			out[host] = addrs
			found.Unlock()
		})
	}
	wait.Wait()
	return out
}

func (c *nameCache) find(ctx context.Context, host string) ([]netip.Addr, error) {
	if addr, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{addr.Unmap()}, nil
	}
	lookup := c.lookup
	if lookup == nil {
		lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	addrs, err := lookup(ctx, host)
	for i := range addrs {
		addrs[i] = addrs[i].Unmap()
	}
	return addrs, err
}

func isLocalName(host string) bool {
	return host == "" || isLoopbackHost(host)
}

func hostOf(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

func hostWithoutPort(value string) string {
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	return strings.ToLower(strings.Trim(value, "[]"))
}

// playHost picks the name players use. It has to lead to this hub, a name
// behind Cloudflare does not pass game traffic. play.example.com comes first
// and works without any setup below a wildcard record.
func (s *Server) playHost(r *stdhttp.Request) string {
	hub, tunnel := hostOf(s.cfg.FrontendBaseURL), ""
	if settings, err := s.appSettings.Get(r.Context()); err == nil {
		tunnel = hostWithoutPort(settings.TunnelServerEndpoint)
	}
	var candidates []string
	domains, _ := s.domains.List(r.Context())
	for _, item := range domains[:min(len(domains), maxPlayDomains)] {
		candidates = append(candidates, playNamePrefix+strings.TrimPrefix(item.Name, "*."))
	}
	candidates = append(candidates, hub, tunnel)
	for _, item := range domains[:min(len(domains), maxPlayDomains)] {
		candidates = append(candidates, strings.TrimPrefix(item.Name, "*."))
	}
	candidates = slices.DeleteFunc(candidates, isLocalName)

	leads := s.names.resolve(r.Context(), candidates)
	own := append(publicInterfaceAddrs(), leads[tunnel]...)
	if len(leads[tunnel]) == 0 {
		own = append(own, leads[hub]...)
	}
	own = slices.DeleteFunc(own, func(addr netip.Addr) bool {
		return s.geoip != nil && s.geoip.Find(addr).ASN == cloudflareASN
	})
	for _, host := range candidates {
		if slices.ContainsFunc(leads[host], func(addr netip.Addr) bool { return slices.Contains(own, addr) }) {
			return host
		}
	}
	if !isLocalName(hub) && len(leads[hub]) == 0 {
		return hub
	}
	if visited, _ := s.visitedHost(r); hostWithoutPort(visited) != "" {
		return hostWithoutPort(visited)
	}
	return defaultHubLocal
}

func publicInterfaceAddrs() []netip.Addr {
	var out []netip.Addr
	local, _ := net.InterfaceAddrs()
	for _, item := range local {
		if prefix, err := netip.ParsePrefix(item.String()); err == nil {
			if addr := prefix.Addr().Unmap(); addr.IsGlobalUnicast() && !geoip.IsLocal(addr) {
				out = append(out, addr)
			}
		}
	}
	return out
}

func playAddress(item domain.PortForward, host string) string {
	if item.Hostname != "" {
		host = item.Hostname
	}
	if game, ok := games.Find(item.Game); ok {
		if game.Beside(item.Protocol, item.ListenPort, item.PortCount) {
			return ""
		}
		if game.PortOptional && item.ListenPort == game.FirstPort() {
			return host
		}
	}
	return net.JoinHostPort(host, strconv.Itoa(item.ListenPort))
}
