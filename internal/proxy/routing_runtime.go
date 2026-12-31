package proxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"portlyn/internal/access"
	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

func clientCertSHA256(r *http.Request) string {
	if r == nil || r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		return ""
	}
	sum := sha256.Sum256(r.TLS.PeerCertificates[0].Raw)
	return hex.EncodeToString(sum[:])
}

func sanitizePortlynIdentityHeaders(headers http.Header) {
	if headers == nil {
		return
	}
	for name := range headers {
		normalized := strings.ReplaceAll(strings.ToLower(name), "_", "-")
		if strings.HasPrefix(normalized, "x-portlyn-") {
			delete(headers, name)
		}
	}
}

func (m *Manager) matchRoute(ctx context.Context, host, path string) (Route, bool) {
	route, found, _ := m.findRoute(ctx, host, path)
	return route, found
}

func (m *Manager) findRoute(ctx context.Context, host, path string) (Route, bool, error) {
	routes, err := m.resolveRoutesForHost(ctx, host)
	for _, route := range routes {
		if matchesPath(route.Path, path) {
			return route, true, nil
		}
	}
	return Route{}, false, err
}

func (m *Manager) resolveRoutesForHost(ctx context.Context, host string) ([]Route, error) {
	host = normalizeHost(host)
	if !validRouteHost(host) {
		return nil, errInvalidRouteHost
	}

	if cached, ok := m.localCache.Get(host); ok {
		if m.metrics != nil {
			m.metrics.ObserveConfigPropagation("local_cache", 0, true)
		}
		return cached, nil
	}

	var (
		configs []RouteConfig
		ok      bool
		err     error
	)
	if m.cache != nil {
		configs, ok, err = m.cache.GetRoutesForHost(ctx, host)
		if err != nil {
			ok = false
			if m.logger != nil {
				m.logger.Warn("shared route cache does not answer, reading from the database", "host", host, "error", err)
			}
		}
	}
	if !ok {
		started := time.Now()
		configs, err = m.routes.GetRoutesForHost(ctx, host)
		if err != nil {
			return nil, err
		}
		if m.cache != nil {
			_ = m.cache.SetRoutesForHost(ctx, host, configs, 30*time.Second)
		}
		if m.metrics != nil {
			m.metrics.ObserveConfigPropagation("routing_store", time.Since(started), false)
		}
	} else if m.metrics != nil {
		m.metrics.ObserveConfigPropagation("shared_cache", 0, true)
	}

	compiled := make([]Route, 0, len(configs))
	for _, config := range configs {
		route, err := m.routeFromConfig(config)
		if err != nil {
			if m.logger != nil {
				m.logger.Error("service cannot be reached until its settings are corrected", "service_id", config.ServiceID, "error", err)
			}
			route = Route{Broken: true, ServiceID: config.ServiceID, ServiceName: config.ServiceName, Host: normalizeHost(config.Host), Path: normalizePath(config.Path), Service: config.Service}
		}
		compiled = append(compiled, route)
	}

	sort.Slice(compiled, func(i, j int) bool {
		return len(compiled[i].Path) > len(compiled[j].Path)
	})
	m.localCache.Add(host, compiled)
	return compiled, nil
}

func (m *Manager) routeFromConfig(config RouteConfig) (Route, error) {
	if len(config.Service.Targets) > 0 {
		return m.routeWithTargets(config)
	}
	targetURL := config.TargetURL
	nodeTarget, viaNode := domain.ResolveNodeTarget(config.Service, config.TargetURL)
	if viaNode {
		targetURL = nodeTarget.URL
	}
	target, err := url.Parse(targetURL)
	if err != nil {
		return Route{}, fmt.Errorf("parse target url for service %d: %w", config.ServiceID, err)
	}

	if err := checkAddressLists(config.AllowCIDRs, config.BlockCIDRs); err != nil {
		return Route{}, fmt.Errorf("compile networks for service %d: %w", config.ServiceID, err)
	}
	rules := limits.ParseLists(config.AllowCIDRs, config.BlockCIDRs)
	rules.AllowedCountries = append([]string{}, config.AllowedCountries...)
	rules.BlockedCountries = append([]string{}, config.BlockedCountries...)
	rules.BlockedASNs = append([]uint{}, config.BlockedASNs...)
	compiledWindows, err := compileAccessWindows(config.AccessWindows)
	if err != nil {
		return Route{}, fmt.Errorf("compile access windows for service %d: %w", config.ServiceID, err)
	}
	accessRules, err := compileServiceRules(config.Service, config.AccessRules, config.InheritedFromGroup)
	if err != nil {
		return Route{}, fmt.Errorf("compile access rules for service %d: %w", config.ServiceID, err)
	}
	standby, err := compileStandby(config)
	if err != nil {
		return Route{}, fmt.Errorf("compile maintenance networks for service %d: %w", config.ServiceID, err)
	}
	revision := config.DeploymentRevision
	if revision == 0 {
		revision = atomic.AddUint64(&m.revision, 1)
	}

	routePath := normalizePath(config.Path)
	effectiveTargetURL := targetURL
	chosenTransport := m.transport
	if viaNode && m.tunnelTransport != nil && m.tunnelDialer != nil && m.tunnelDialer.Started() {
		chosenTransport = m.tunnelTransport
	} else if m.tunnelDialer != nil && m.tunnelDialer.Started() && domain.WaitsForNode(config.Service) {
		chosenTransport = waitingTransport
	}
	upstreamServerName := upstreamTLSServerName(config.Service, config.TargetURL)
	switch {
	case strings.TrimSpace(config.Service.UpstreamCAPEM) != "":
		caPEM := strings.TrimSpace(config.Service.UpstreamCAPEM)
		pinned := m.sharedTransport(chosenTransport, "ca "+upstreamServerName+" "+caPEM, func(base *http.Transport) *http.Transport {
			return pinnedUpstreamTransport(base, caPEM, upstreamServerName)
		})
		if pinned != nil {
			chosenTransport = pinned
		}
	case config.Service.UpstreamSkipVerify:
		chosenTransport = m.sharedTransport(chosenTransport, "insecure "+upstreamServerName, func(base *http.Transport) *http.Transport {
			return insecureUpstreamTransport(serverNameUpstreamTransport(base, upstreamServerName))
		})
	case upstreamServerName != "" && target.Scheme == "https" && (viaNode || strings.TrimSpace(config.Service.UpstreamServerName) != ""):
		chosenTransport = m.sharedTransport(chosenTransport, "name "+upstreamServerName, func(base *http.Transport) *http.Transport {
			return serverNameUpstreamTransport(base, upstreamServerName)
		})
	}
	chosenTransport = m.withDelivery(chosenTransport, config.Delivery, target.Scheme)
	strippedPath := routePath
	if config.Delivery.KeepPath {
		strippedPath = "/"
	}
	proxy := reverseProxyForTarget(target, chosenTransport, strippedPath, m.forwardedProto, m.authoritativeClientIP, config.Service.PassHostHeader)
	if viaNode && !config.Service.PassHostHeader {
		director := proxy.Director
		proxy.Director = func(req *http.Request) {
			director(req)
			req.Host = nodeTarget.Host
		}
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		if try := attemptOf(r.Context()); try != nil {
			try.err = err
			return
		}
		// Whoever hangs up, or needs no sign-in, must not close the service for the others.
		if hangs(err) && r.Context().Err() == nil && !isMarkedPreflight(r) {
			m.recordTargetFailure(effectiveTargetURL, err)
		}
		m.unanswered(w, r, Route{ServiceName: config.ServiceName, Standby: standby}, err)
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		try, preflight := attemptOf(resp.Request.Context()), isMarkedPreflight(resp.Request)
		if try != nil {
			if err := try.respond(); err != nil {
				return err
			}
		}
		switch {
		case preflight:
			keepPreflightAnswer(resp)
		case try == nil:
			m.recordTargetSuccess(effectiveTargetURL)
		}
		return nil
	}

	return Route{
		ServiceID:           config.ServiceID,
		ServiceName:         config.ServiceName,
		Host:                normalizeHost(config.Host),
		Path:                routePath,
		TargetURL:           effectiveTargetURL,
		TLSMode:             config.TLSMode,
		Service:             config.Service,
		Terms:               access.Given(config.Service, config.EffectivePolicy, config.EffectiveMethod, config.EffectiveMethodConfig),
		InheritedFromGroup:  config.InheritedFromGroup,
		Limits:              rules,
		CompiledWindows:     compiledWindows,
		AccessRules:         accessRules,
		DeploymentRevision:  revision,
		Standby:             standby,
		ReverseProxyHandler: m.deliver(proxy, config, target, strippedPath),
	}, nil
}

func directProto(r *http.Request) string {
	if r != nil && r.TLS != nil {
		return "https"
	}
	return "http"
}

func targetHostForLogs(rawURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(parsed.Hostname()))
}

func writeProxyError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	payload := map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
			"status":  status,
		},
	}
	_ = json.NewEncoder(w).Encode(payload)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func statusCode(status int) string {
	if status == http.StatusUnauthorized {
		return "unauthorized"
	}
	return "forbidden"
}

func statusMessage(status int) string {
	if status == http.StatusUnauthorized {
		return "sign in to use this service"
	}
	return "complete account setup before using this service"
}

func matchesPath(routePath, requestPath string) bool {
	if routePath == "/" {
		return true
	}
	if requestPath == routePath {
		return true
	}
	return strings.HasPrefix(requestPath, strings.TrimRight(routePath, "/")+"/")
}

func stripRoutePrefix(routePath, requestPath string) string {
	if requestPath == "" || routePath == "/" {
		if requestPath == "" {
			return "/"
		}
		return requestPath
	}
	if requestPath == routePath {
		return "/"
	}
	trimmedRoutePath := strings.TrimRight(routePath, "/")
	if strings.HasPrefix(requestPath, trimmedRoutePath+"/") {
		trimmed := strings.TrimPrefix(requestPath, trimmedRoutePath)
		if trimmed == "" {
			return "/"
		}
		return trimmed
	}
	return requestPath
}

var errInvalidRouteHost = errors.New("invalid route host")

func validRouteHost(host string) bool {
	if host == "" || len(host) > 253 || strings.Count(host, ".")+1 > 127 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" {
			return false
		}
	}
	return true
}

func normalizeHost(value string) string {
	host := strings.TrimSpace(strings.ToLower(value))
	if idx := strings.Index(host, ":"); idx >= 0 {
		return host[:idx]
	}
	return host
}
