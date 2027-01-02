package main

import (
	"context"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/miekg/dns"

	"portlyn/internal/acme"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/routing"
	"portlyn/internal/tunnel"
	"portlyn/internal/tunneldns"
)

type settingsReader interface {
	Get(ctx context.Context) (*domain.AppSettings, error)
}

// deviceServices are what connected devices find on the tunnel address of the hub.
type deviceServices struct {
	cfg      config.Config
	manager  *tunnel.Manager
	server   *tunnel.Server
	acme     *acme.Manager
	settings settingsReader
	routes   routing.Store
	proxy    http.Handler
	https    bool
	logger   *slog.Logger
}

func (d deviceServices) start() error {
	handler := proxy.FromTunnel(d.proxy, d.manager.DeviceAt)
	plain := d.serve(d.acme.ChallengeHandler(d.acme.RedirectHandler(handler)))
	services := tunnel.HubServices{TCP: map[int]func(net.Listener){}, UDP: map[int]func(net.PacketConn){}}
	// The ports outside work inside as well, so that no link has to change.
	for _, port := range []int{80, portOf(d.cfg.ProxyHTTPAddr)} {
		services.TCP[port] = plain
	}
	if d.https {
		serve := d.serve(d.acme.ChallengeHandler(handler))
		encrypted := func(listener net.Listener) { serve(tls.NewListener(listener, d.acme.TLSConfig())) }
		for _, port := range []int{443, portOf(d.cfg.ProxyHTTPSAddr)} {
			services.TCP[port] = encrypted
		}
	}
	delete(services.TCP, 0)
	names := tunneldns.New(tunneldns.Options{Load: d.names, Dial: d.dial, Logger: d.logger})
	services.TCP[53], services.UDP[53] = names.ServeTCP, names.ServeUDP
	return d.server.Offer(services)
}

func (d deviceServices) serve(handler http.Handler) func(net.Listener) {
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	return func(listener net.Listener) {
		d.logger.Debug("serving devices ended", "error", server.Serve(listener))
	}
}

func (d deviceServices) names(ctx context.Context) (tunneldns.Settings, error) {
	settings, err := d.settings.Get(ctx)
	if err != nil {
		return tunneldns.Settings{}, err
	}
	address, err := netip.ParseAddr(strings.TrimSpace(settings.TunnelServerTunnelIP))
	if err != nil {
		return tunneldns.Settings{}, err
	}
	out := tunneldns.Settings{Enabled: settings.TunnelDNSEnabled, Address: address}
	if !out.Enabled {
		return out, nil
	}
	routes, err := d.routes.ListRoutes(ctx, routing.RouteFilter{})
	if err != nil {
		return tunneldns.Settings{}, err
	}
	dashboard := d.cfg
	useStoredAddress(ctx, &dashboard, d.settings)
	// Behind another proxy that ends HTTPS, the names have to keep leading there.
	served := d.https || strings.HasPrefix(strings.ToLower(dashboard.FrontendBaseURL), "http://")
	for _, route := range routes {
		if route.Service.Enabled && (served || route.Service.DevicesOnly) {
			out.Names = append(out.Names, route.Host)
		}
	}
	if host := hostnameFromURL(dashboard.FrontendBaseURL); served && strings.Contains(host, ".") {
		out.Names = append(out.Names, host)
	}
	if settings.TunnelDNSResolver != "" {
		resolver, err := tunnel.ResolverAddress(settings.TunnelDNSResolver)
		if err != nil {
			return tunneldns.Settings{}, err
		}
		out.Upstreams = []string{resolver.String()}
		return out, nil
	}
	if system, err := dns.ClientConfigFromFile("/etc/resolv.conf"); err == nil {
		for _, server := range system.Servers {
			out.Upstreams = append(out.Upstreams, net.JoinHostPort(server, system.Port))
		}
	}
	return out, nil
}

// dial reaches a resolver behind a node through the tunnel.
func (d deviceServices) dial(ctx context.Context, network, address string) (net.Conn, error) {
	if target, err := netip.ParseAddrPort(address); err == nil && d.server.Reaches(target.Addr()) {
		return d.server.DialContext(ctx, network, address)
	}
	return (&net.Dialer{}).DialContext(ctx, network, address)
}

func portOf(address string) int {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return 0
	}
	number, _ := strconv.Atoi(port)
	return number
}
