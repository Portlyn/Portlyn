package http

import (
	"context"
	"errors"
	"fmt"
	"net"
	stdhttp "net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/forwarded"
	"portlyn/internal/netguard"
	"portlyn/internal/tunnel"
)

var errHostNotFound = errors.New("host not found")

// ensureTunnel turns the tunnel on for the first node or device. The address
// of the dashboard serves as the public address.
func (s *Server) ensureTunnel(w stdhttp.ResponseWriter, r *stdhttp.Request) bool {
	if s.tunnel == nil {
		return true
	}
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return false
	}
	if settings.TunnelEnabled && strings.TrimSpace(settings.TunnelServerEndpoint) != "" {
		if err := s.tunnel.Sync(r.Context()); err != nil {
			s.tunnelError(w, err)
			return false
		}
		return true
	}
	enabled := true
	change, changed := tunnel.SettingsChange{Enabled: &enabled}, map[string]any{"tunnel_enabled": true}
	if strings.TrimSpace(settings.TunnelServerEndpoint) == "" {
		endpoint, err := s.suggestEndpoint(r, settings)
		if err != nil {
			s.tunnelError(w, err)
			return false
		}
		change.Endpoint, changed["tunnel_server_endpoint"] = &endpoint, endpoint
	}
	if s.refuseLockedSettings(w, r, settings, changed) {
		return false
	}
	if settings, err = s.tunnel.UpdateSettings(r.Context(), change); err != nil {
		s.tunnelError(w, err)
		return false
	}
	s.logTunnelSettings(r, settings)
	return true
}

// suggestEndpoint prefers the configured address over the one in the browser,
// which may be the bare IP address during the setup.
func (s *Server) suggestEndpoint(r *stdhttp.Request, settings *domain.AppSettings) (string, error) {
	configured := ""
	if parsed, err := url.Parse(strings.TrimSpace(settings.FrontendBaseURL)); err == nil {
		configured = parsed.Hostname()
	}
	var problem error
	for _, candidate := range []struct {
		host   string
		proven bool
	}{{configured, false}, {s.requestHost(r), true}} {
		if candidate.host == "" {
			continue
		}
		err := s.checkPublicHost(r.Context(), candidate.host)
		if err == nil || (candidate.proven && errors.Is(err, errHostNotFound)) {
			if s.cfg.TunnelPublicPort > 0 && s.cfg.TunnelPublicPort != settings.TunnelListenPort {
				return net.JoinHostPort(candidate.host, strconv.Itoa(s.cfg.TunnelPublicPort)), nil
			}
			return candidate.host, nil
		}
		if problem == nil || errors.Is(problem, errHostNotFound) {
			problem = err
		}
	}
	if _, ok := errors.AsType[*tunnel.SettingError](problem); !ok {
		problem = &tunnel.SettingError{Code: "tunnel_address_missing", Message: "enter the public name or IP address of this server"}
	}
	return "", problem
}

func (s *Server) requestHost(r *stdhttp.Request) string {
	host := r.Host
	if addr, ok := forwarded.Peer(r); ok && (addr.Unmap().IsLoopback() || s.requestFromTrustedProxy(r)) {
		if name := forwarded.First(r.Header.Get("X-Forwarded-Host")); name != "" {
			host = name
		}
	}
	name, _, err := tunnel.SplitEndpoint(host)
	if err != nil {
		return ""
	}
	return name
}

func (s *Server) checkEndpoint(ctx context.Context, endpoint string) error {
	if strings.TrimSpace(endpoint) == "" {
		return nil
	}
	host, _, err := tunnel.SplitEndpoint(endpoint)
	if err != nil {
		return err
	}
	err = s.checkPublicHost(ctx, host)
	if errors.Is(err, errHostNotFound) {
		return nil
	}
	if setting, ok := errors.AsType[*tunnel.SettingError](err); ok && setting.Code == "tunnel_address_local" && s.cfg.AllowInsecureDevMode {
		return nil
	}
	return err
}

// checkPublicHost finds addresses that the tunnel can never be reached at.
func (s *Server) checkPublicHost(ctx context.Context, host string) error {
	local := &tunnel.SettingError{Code: "tunnel_address_local", Message: fmt.Sprintf("other machines cannot reach %s; enter the public name or IP address of this server", host)}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return local
	}
	addresses := []netip.Addr{}
	if addr, err := netip.ParseAddr(host); err == nil {
		addresses = append(addresses, addr)
	} else {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if addresses, err = s.lookupHost(ctx, host); err != nil || len(addresses) == 0 {
			return errHostNotFound
		}
	}
	reachable := false
	for _, addr := range addresses {
		if netguard.IsCloudflare(addr) {
			return &tunnel.SettingError{Code: "tunnel_address_proxied", Message: fmt.Sprintf("%s runs through the Cloudflare proxy, which does not pass the tunnel on; enter the IP address of this server or a name without the proxy", host)}
		}
		reachable = reachable || !addr.Unmap().IsLoopback()
	}
	if !reachable {
		return local
	}
	return nil
}
