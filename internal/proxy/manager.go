package proxy

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"portlyn/internal/accesslog"
	"portlyn/internal/audit"
	"portlyn/internal/auth"
	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/limits"
	"portlyn/internal/lockdown"
	"portlyn/internal/observability"
	"portlyn/internal/webterm"
)

type Manager struct {
	routes                    RoutingStore
	services                  ServiceDeploymentStore
	cache                     ConfigCache
	bus                       ConfigBus
	auth                      *auth.Service
	audit                     *audit.Logger
	logger                    *slog.Logger
	transport                 *http.Transport
	revision                  uint64
	localCache                *ttlLRU[string, []Route]
	startOnce                 sync.Once
	metrics                   *observability.Metrics
	breakersMu                sync.Mutex
	transportsMu              sync.Mutex
	transports                map[string]*http.Transport
	breakers                  map[string]*targetCircuitState
	adminHost                 string
	trustedProxyCIDRs         []string
	bootstrapAdminEnabled     bool
	bootstrapAdminAllowRemote bool
	adminUI                   http.Handler
	adminAPI                  http.Handler
	tunnelTransport           *http.Transport
	tunnelDialer              TunnelDialer
	limits                    limits.Checker
	lockdown                  *lockdown.Switch
	clientCertHeaderSecret    string
	accessLog                 *accesslog.Recorder
	deniedAudit               *denialThrottle
	forwarders                *forwarderDetector
	terminals                 *webterm.Gateway
	forwarderHook             func(context.Context, domain.ForwarderReport)
	visits                    *visitTracker
	clientCerts               ClientCertChecker
	targets                   *targetBook
	wakes                     wakeBook
	look                      lookSource
}

type RuntimeRoute struct {
	ServiceID          uint                 `json:"service_id"`
	ServiceName        string               `json:"service_name"`
	Host               string               `json:"host"`
	Path               string               `json:"path"`
	TargetURL          string               `json:"target_url"`
	DomainName         string               `json:"domain_name"`
	AccessMode         string               `json:"access_mode"`
	AccessMethod       string               `json:"access_method"`
	InheritedFromGroup *domain.ServiceGroup `json:"inherited_from_group,omitempty"`
	DeploymentRevision uint64               `json:"deployment_revision"`
	LastDeployedAt     *time.Time           `json:"last_deployed_at,omitempty"`
	UseGroupPolicy     bool                 `json:"use_group_policy"`
}

type Route struct {
	// Broken services answer with an error, so that a service with a shorter path
	// on the same host does not take over their requests.
	Broken                bool
	ServiceID             uint
	ServiceName           string
	Host                  string
	Path                  string
	TargetURL             string
	TLSMode               string
	Service               domain.Service
	EffectivePolicy       domain.AccessPolicy
	EffectiveMethod       string
	EffectiveMethodConfig domain.JSONObject
	InheritedFromGroup    *domain.ServiceGroup
	Limits                limits.Rules
	CompiledWindows       []compiledAccessWindow
	AccessRules           []compiledAccessRule
	DeploymentRevision    uint64
	Standby               standby
	ReverseProxyHandler   http.Handler
	OpenedByKey           *domain.ServiceKey
	// Targets replaces the handler for services with several targets.
	Targets []RouteTarget
}

type compiledAccessWindow struct {
	Name         string
	Weekdays     map[time.Weekday]struct{}
	StartMinutes int
	EndMinutes   int
	Location     *time.Location
}

type ManagerOptions struct {
	LocalCacheTTL               time.Duration
	LocalCacheCapacity          int
	AdminHost                   string
	TrustedProxyCIDRs           []string
	BootstrapAdminEnabled       bool
	BootstrapAdminAllowRemote   bool
	AdminUITargetURL            string
	AdminAPITargetURL           string
	EmbeddedAdminUI             http.Handler
	EmbeddedAdminUIScriptHashes []string
	TunnelDialer                TunnelDialer
	Limits                      limits.Checker
	Lockdown                    *lockdown.Switch
	ServiceDeploymentStore      ServiceDeploymentStore
	BlockPrivateUpstreams       bool
	ClientCertHeaderSecret      string
	AccessLog                   *accesslog.Recorder
}

type TunnelDialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
	Started() bool
}

type targetCircuitState struct {
	consecutiveFailures int
	degradedUntil       time.Time
	lastError           string
}

type ServiceDeploymentStore interface {
	GetByID(ctx context.Context, id uint) (*domain.Service, error)
	Update(ctx context.Context, item *domain.Service) error
}

// responseTimeout is how long an app may think before it sends anything.
// Exports, transcoding and long polling need minutes.
const responseTimeout = 5 * time.Minute

// ownAPITransport reaches the API of this process. The limits for services do
// not fit it: it is always local, and a certificate request takes a while.
func ownAPITransport() *http.Transport {
	return &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		MaxIdleConnsPerHost:   32,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 5 * time.Minute,
	}
}

func NewManager(routingStore RoutingStore, cache ConfigCache, bus ConfigBus, authService *auth.Service, auditLogger *audit.Logger, logger *slog.Logger, metrics *observability.Metrics, options ManagerOptions) *Manager {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: quickWhenSeveral((&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
			Control:   makeDialControl(options.BlockPrivateUpstreams),
		}).DialContext),
		MaxIdleConns:          512,
		MaxIdleConnsPerHost:   128,
		MaxConnsPerHost:       0,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ResponseHeaderTimeout: responseTimeout,
		ForceAttemptHTTP2:     true,
	}
	if options.LocalCacheTTL <= 0 {
		options.LocalCacheTTL = 5 * time.Second
	}
	if options.LocalCacheCapacity <= 0 {
		options.LocalCacheCapacity = 1024
	}

	var tunnelTransport *http.Transport
	if options.TunnelDialer != nil {
		dialer := options.TunnelDialer
		tunnelTransport = &http.Transport{
			DialContext:           quickWhenSeveral(dialer.DialContext),
			MaxIdleConns:          128,
			MaxIdleConnsPerHost:   32,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
			ResponseHeaderTimeout: responseTimeout,
		}
	}

	manager := &Manager{
		forwarders:                newForwarderDetector(),
		targets:                   newTargetBook(),
		routes:                    routingStore,
		services:                  options.ServiceDeploymentStore,
		cache:                     cache,
		bus:                       bus,
		auth:                      authService,
		audit:                     auditLogger,
		logger:                    logger,
		transport:                 transport,
		localCache:                newTTLLRU[string, []Route](options.LocalCacheCapacity, options.LocalCacheTTL),
		metrics:                   metrics,
		breakers:                  make(map[string]*targetCircuitState),
		transports:                map[string]*http.Transport{},
		adminHost:                 normalizeHost(options.AdminHost),
		trustedProxyCIDRs:         append([]string(nil), options.TrustedProxyCIDRs...),
		bootstrapAdminEnabled:     options.BootstrapAdminEnabled,
		bootstrapAdminAllowRemote: options.BootstrapAdminAllowRemote,
		tunnelTransport:           tunnelTransport,
		tunnelDialer:              options.TunnelDialer,
		limits:                    options.Limits,
		lockdown:                  options.Lockdown,
		clientCertHeaderSecret:    options.ClientCertHeaderSecret,
		accessLog:                 options.AccessLog,
		deniedAudit:               newDenialThrottle(time.Minute, 60),
		visits:                    newVisitTracker(),
		look:                      lookSource{auth: authService},
	}
	if options.EmbeddedAdminUI != nil {
		manager.adminUI = withStaticSecurityHeaders(options.EmbeddedAdminUI, options.EmbeddedAdminUIScriptHashes)
	} else {
		manager.adminUI = manager.adminProxy(options.AdminUITargetURL, transport)
	}
	manager.adminAPI = manager.adminProxy(options.AdminAPITargetURL, ownAPITransport())
	return manager
}

func (m *Manager) adminProxy(rawURL string, transport *http.Transport) http.Handler {
	target, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || target.Host == "" {
		return nil
	}
	return reverseProxyForTarget(target, transport, "/", m.forwardedProto, m.adminClientIP, false)
}

func (m *Manager) Start(ctx context.Context) {
	m.startOnce.Do(func() {
		if m.forwarders != nil {
			go m.runForwarderDetection(ctx)
		}
		go m.watchVisits(ctx)
		if m.bus == nil {
			return
		}
		events := m.bus.SubscribeRouteChanged(ctx)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case event, ok := <-events:
					if !ok {
						return
					}
					if host := normalizeHost(event.Host); domain.IsWildcardHost(host) {
						m.localCache.Purge()
					} else {
						m.localCache.Remove(host)
					}
				}
			}
		}()
	})
}

func (m *Manager) SyncAllServicesFromDB(context.Context) error {
	m.localCache.Purge()
	return nil
}

func (m *Manager) InvalidateHost(ctx context.Context, host string) error {
	started := time.Now()
	host = normalizeHost(host)
	wildcard := domain.IsWildcardHost(host)
	if wildcard {
		m.localCache.Purge()
	} else {
		m.localCache.Remove(host)
	}
	if m.cache != nil {
		invalidate := func() error { return m.cache.InvalidateHost(ctx, host) }
		if wildcard {
			invalidate = func() error { return m.cache.InvalidateAll(ctx) }
		}
		if err := invalidate(); err != nil {
			return err
		}
	}
	if m.bus != nil {
		if err := m.bus.PublishRouteChanged(ctx, host); err != nil {
			return err
		}
	}
	if m.metrics != nil {
		m.metrics.ObserveConfigPropagation("invalidate_host", time.Since(started), false)
	}
	return nil
}

func (m *Manager) ApplyServiceChange(ctx context.Context, serviceID uint) (*domain.Service, error) {
	config, err := m.routes.GetRouteByID(ctx, fmt.Sprintf("%d", serviceID))
	if err != nil {
		return nil, err
	}
	if m.services != nil {
		service, err := m.services.GetByID(ctx, serviceID)
		if err != nil {
			return nil, err
		}
		now := time.Now().UTC()
		service.LastDeployedAt = &now
		service.DeploymentRevision++
		if err := m.services.Update(ctx, service); err != nil {
			return nil, err
		}
	}
	if err := m.InvalidateHost(ctx, config.Host); err != nil {
		return nil, err
	}
	serviceCopy := config.Service
	if m.services != nil {
		if service, err := m.services.GetByID(ctx, serviceID); err == nil {
			serviceCopy = *service
		}
	}
	return &serviceCopy, nil
}

func (m *Manager) RemoveService(ctx context.Context, serviceID uint) error {
	config, err := m.routes.GetRouteByID(ctx, fmt.Sprintf("%d", serviceID))
	if err != nil {
		return nil
	}
	return m.InvalidateHost(ctx, config.Host)
}

func (m *Manager) RuntimeRoutes() []RuntimeRoute {
	configs, err := m.routes.ListRoutes(context.Background(), RouteFilter{})
	if err != nil {
		return nil
	}

	out := make([]RuntimeRoute, 0, len(configs))
	for _, route := range configs {
		item := RuntimeRoute{
			ServiceID:          route.ServiceID,
			ServiceName:        route.ServiceName,
			Host:               normalizeHost(route.Host),
			Path:               normalizePath(route.Path),
			TargetURL:          route.TargetURL,
			DomainName:         route.Service.Domain.Name,
			AccessMode:         route.EffectivePolicy.AccessMode,
			AccessMethod:       route.EffectiveMethod,
			DeploymentRevision: route.DeploymentRevision,
			LastDeployedAt:     route.LastDeployedAt,
			UseGroupPolicy:     route.Service.UseGroupPolicy,
		}
		if route.InheritedFromGroup != nil {
			copyGroup := *route.InheritedFromGroup
			item.InheritedFromGroup = &copyGroup
		}
		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Host == out[j].Host {
			return out[i].Path < out[j].Path
		}
		return out[i].Host < out[j].Host
	})
	return out
}

func (m *Manager) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		startedAt := time.Now()
		r = m.look.attach(r)
		writer := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		var matchedRoute *Route
		var matchedRule *compiledAccessRule
		var user *domain.User
		outcome := "proxied"
		reason := "upstream"

		defer func() {
			m.logAccess(r, writer, startedAt, matchedRoute, matchedRule, user, outcome, reason)
		}()

		canonicalPath, ok := canonicalRequestPath(r.URL.Path)
		if !ok {
			outcome = "denied"
			reason = "non_canonical_path"
			writeProxyError(writer, http.StatusBadRequest, "invalid_path", "request path must not contain dot segments")
			return
		}

		if m.handleSessionBridge(writer, r) {
			outcome = "session_bridge"
			reason = "session_bridge"
			return
		}
		if m.handleRouteAccessBridge(writer, r) {
			outcome = "route_access_bridge"
			reason = "route_access_bridge"
			return
		}
		if handled, refused := m.handleMagicLink(writer, r); handled {
			outcome = "magic_link"
			reason = "magic_link"
			if refused != "" {
				outcome, reason = refusalOutcome(refused), refused
			}
			return
		}

		host := normalizeHost(r.Host)
		path := normalizePath(r.URL.Path)

		if m.allowAdminHost(host, r) {
			sanitizePortlynIdentityHeaders(r.Header)
			m.markUnknownClient(r)
			if fingerprint := clientCertSHA256(r); fingerprint != "" {
				r.Header.Set(clientcert.FingerprintHeader, fingerprint)
				if m.clientCertHeaderSecret != "" {
					r.Header.Set(clientcert.SignatureHeader, clientcert.Sign(m.clientCertHeaderSecret, fingerprint))
				}
			}
			if m.handleAdminHost(writer, r, path) {
				outcome = "admin"
				reason = "admin_host"
				return
			}
		}

		if m.bootstrapAdminEnabled && !m.bootstrapAdminAllowRemote && isBootstrapAdminHost(host) && !isLocalRequestSource(r) {
			outcome = "denied"
			reason = "bootstrap_admin_local_only"
			writeBootstrapAdminHint(writer)
			return
		}

		route, ok := m.matchRoute(r.Context(), host, path)
		if !ok {
			outcome = "not_found"
			reason = "route_miss"
			http.NotFound(writer, r)
			return
		}
		if strings.Contains(path, ";") {
			paramRoute, found := m.matchRoute(r.Context(), host, normalizePath(stripPathParams(path)))
			if !found || paramRoute.ServiceID != route.ServiceID || paramRoute.Path != route.Path {
				outcome = "denied"
				reason = "ambiguous_path"
				writeProxyError(writer, http.StatusBadRequest, "invalid_path", "request path parameters change the matched route")
				return
			}
		}
		matchedRoute = &route
		key := takeServiceKey(r, route.ServiceID)
		sanitizePortlynIdentityHeaders(r.Header)
		var closed bool
		var refused string
		if matchedRule, closed, refused = m.passBeforeSignIn(writer, r, &route, path, requestMethods(r)); refused != "" {
			outcome, reason = refusalOutcome(refused), refused
			return
		}
		allowedByRule := !closed && matchedRule != nil && matchedRule.Action == domain.AccessRuleAllow
		preflight := !closed && !allowedByRule && !openToEverybody(route) && answersPreflight(route) && isCORSPreflight(r)

		var device *clientcert.Result
		if !allowedByRule && !preflight {
			if device, refused = m.checkClientCert(writer, &r, route); refused != "" {
				outcome = "denied"
				reason = refused
				return
			}
			if device == nil {
				if done, why := m.openWithKey(writer, r, &route, key, path, closed); done != "" {
					outcome, reason = done, why
					return
				}
				allowedByRule = route.OpenedByKey != nil
			}
		}

		var groupIDs []uint
		sharedLink := !closed && !allowedByRule && !preflight && m.openedBySharedLink(r, route)
		if preflight {
			r, ok = asPreflight(r), true
		} else if allowedByRule {
			ok = true
		} else if device != nil {
			user, groupIDs, ok, sharedLink = device.User, device.GroupIDs, true, false
			if user == nil && route.EffectivePolicy.AccessMode != domain.AccessModeRestricted {
				user, groupIDs, _, _ = m.authenticateProxyRequest(r)
			}
		} else if sharedLink {
			user, groupIDs, _, _ = m.authenticateProxyRequest(r)
			ok = true
		} else {
			user, groupIDs, ok = m.authorizeRequest(writer, r, route)
		}
		if !ok {
			outcome = "denied"
			reason = "authz"
			if status := writer.Status(); status == http.StatusFound || (status == http.StatusUnauthorized && !m.sentPortlynCredential(r)) {
				reason = "login_required"
			}
			return
		}

		if route.EffectivePolicy.AccessMode == domain.AccessModeRestricted && !allowedByRule && !preflight && !sharedLink {
			if !AllowedByRestrictedPolicy(user, groupIDs, route.EffectivePolicy) {
				outcome = "denied"
				reason = "restricted_policy"
				if !wantsHTML(r) {
					writeProxyError(writer, http.StatusForbidden, "forbidden", "restricted service policy denied access")
				} else {
					m.redirectToRouteForbidden(writer, r, route)
				}
				return
			}
		}

		if route.Service.IsTerminal() {
			tied, leave := m.followVisit(r, route, user, false)
			defer leave()
			m.serveTerminal(writer, tied, route, user)
			return
		}
		if user != nil {
			r.Header.Set("X-Portlyn-User-Email", user.Email)
			r.Header.Set("X-Portlyn-User-Role", user.Role)
			r.Header.Set("X-Portlyn-User-ID", fmt.Sprintf("%d", user.ID))
		}
		if fingerprint := clientCertSHA256(r); fingerprint != "" {
			r.Header.Set("X-Portlyn-Client-Cert-SHA256", fingerprint)
		} else {
			r.Header.Del("X-Portlyn-Client-Cert-SHA256")
		}
		if degraded, degradedReason := m.isTargetDegraded(route.TargetURL); degraded && route.Targets == nil {
			outcome = "degraded"
			reason = degradedReason
			if route.Standby.WhenDown {
				refuseForMaintenance(writer, r, route)
				return
			}
			refuse(writer, r, http.StatusServiceUnavailable, "target_degraded", "target temporarily degraded after repeated upstream failures", notAnswering(route))
			return
		}
		if byAccount := user != nil && device == nil && !sharedLink; !byAccount && !route.Service.StaysOpen {
			ctx, done := m.lockdown.WhileOpen(r.Context())
			defer done()
			r = r.WithContext(ctx)
		}
		if !allowedByRule && !preflight && device == nil {
			tied, leave := m.followVisit(r, route, user, sharedLink)
			defer leave()
			r = tied
		}
		sticky := stickyTarget(r, route)
		m.stripPortlynCredentials(r)
		if strings.HasPrefix(r.URL.Path, "/") && canonicalPath != r.URL.Path {
			setCanonicalPath(r.URL, canonicalPath)
		}
		if route.Targets != nil {
			outcome, reason = m.serveTargets(writer, r, &route, sticky, !preflight)
			return
		}
		route.ReverseProxyHandler.ServeHTTP(writer, r)
	})
}

func (m *Manager) isAdminHost(host string) bool {
	normalized := normalizeHost(host)
	if m.adminHost != "" && normalized == m.adminHost {
		return true
	}
	return m.bootstrapAdminEnabled && isBootstrapAdminHost(normalized)
}

func (m *Manager) allowAdminHost(host string, r *http.Request) bool {
	normalized := normalizeHost(host)
	if m.adminHost != "" && normalized == m.adminHost {
		return true
	}
	if !m.bootstrapAdminEnabled || !isBootstrapAdminHost(normalized) {
		return false
	}
	if m.bootstrapAdminAllowRemote {
		return true
	}
	return isLocalRequestSource(r)
}

func (m *Manager) handleAdminHost(w http.ResponseWriter, r *http.Request, path string) bool {
	if strings.HasPrefix(path, "/api/") || path == "/livez" || path == "/readyz" || path == "/healthz" || path == "/metrics" || path == "/install.sh" || path == "/install.ps1" {
		if m.adminAPI != nil {
			m.adminAPI.ServeHTTP(w, r)
			return true
		}
		return false
	}

	if m.adminUI != nil {
		m.adminUI.ServeHTTP(w, r)
		return true
	}
	return false
}

func (m *Manager) handleSessionBridge(w http.ResponseWriter, r *http.Request) bool {
	if normalizePath(r.URL.Path) != "/_portlyn/session-bridge" {
		return false
	}
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		writeProxyError(w, http.StatusBadRequest, "invalid_token", "missing session bridge token")
		return true
	}
	claims, err := m.auth.ParseSessionBridgeToken(token)
	if err != nil {
		writeProxyError(w, http.StatusUnauthorized, "invalid_token", "invalid session bridge token")
		return true
	}
	if normalizeHost(claims.Host) != normalizeHost(r.Host) {
		writeProxyError(w, http.StatusForbidden, "forbidden", "session bridge host mismatch")
		return true
	}
	if !m.auth.ConsumeBridgeToken(r.Context(), claims.ID) {
		writeProxyError(w, http.StatusUnauthorized, "invalid_token", "session bridge token already used")
		return true
	}
	hostToken, err := m.auth.IssueHostSessionToken(claims)
	if err != nil {
		writeProxyError(w, http.StatusInternalServerError, "cookie_error", "could not establish the session")
		return true
	}
	m.auth.SetSessionCookieForHost(w, hostToken, normalizeHost(r.Host), m.forwardedProto(r) == "https")
	redirectToReturnPath(w, r, r.URL.Query().Get("returnTo"))
	return true
}

func (m *Manager) logAccess(r *http.Request, writer middleware.WrapResponseWriter, startedAt time.Time, route *Route, rule *compiledAccessRule, user *domain.User, outcome, reason string) {
	if writer == nil {
		return
	}

	statusCode := writer.Status()
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	latency := time.Since(startedAt)

	requestID := middleware.GetReqID(r.Context())
	remoteAddr := m.authoritativeClientIP(r)
	if remoteAddr == "" {
		remoteAddr = r.RemoteAddr
	}
	peerAddr := r.RemoteAddr
	if peer, err := parseClientIP(r.RemoteAddr); err == nil {
		peerAddr = peer.String()
	}
	clientIPTrusted := remoteAddr != peerAddr
	place := m.placeOf(remoteAddr)
	args := []any{
		"component", "proxy",
		"kind", "proxy_access",
		"request_id", requestID,
		"trace_id", requestID,
		"method", r.Method,
		"host", normalizeHost(r.Host),
		"path", r.URL.Path,
		"status", statusCode,
		"latency_ms", latency.Milliseconds(),
		"bytes", writer.BytesWritten(),
		"outcome", outcome,
		"reason", reason,
		"remote_addr", remoteAddr,
		"peer_addr", peerAddr,
		"client_ip_trusted", clientIPTrusted,
		"user_agent", r.UserAgent(),
	}

	var userID *uint
	var resourceID *uint
	resourceType := "proxy_request"
	action := "proxy_access"
	details := map[string]any{
		"outcome": outcome,
		"reason":  reason,
		"bytes":   writer.BytesWritten(),
	}
	if clientIPTrusted {
		details["peer_addr"] = peerAddr
	}
	if place.Country != "" {
		details["country"] = place.Country
	}
	if place.ASN != 0 {
		details["asn"] = place.ASN
		details["operator"] = place.Operator
	}

	if route != nil {
		args = append(args,
			"service_id", route.ServiceID,
			"service_name", route.ServiceName,
			"target_host", targetHostForLogs(route.TargetURL),
			"route_host", route.Host,
			"route_path", route.Path,
			"access_mode", route.EffectivePolicy.AccessMode,
			"access_method", route.EffectiveMethod,
			"deployment_revision", route.DeploymentRevision,
		)
		m.observeForwarder(r, normalizeHost(r.Host))
		resourceID = &route.ServiceID
		resourceType = "service"
		details["service_name"] = route.ServiceName
		details["target_host"] = targetHostForLogs(route.TargetURL)
		details["route_path"] = route.Path
		if route.OpenedByKey != nil {
			args = append(args, "service_key", route.OpenedByKey.Name)
		}
	}
	if name := clientCertName(r); name != "" {
		details["client_cert"] = name
	}
	if rule != nil {
		args = append(args, "access_rule", rule.Index, "access_rule_name", rule.Name, "access_rule_action", rule.Action)
		details["access_rule"] = rule.Index
		details["access_rule_name"] = rule.Name
		details["access_rule_action"] = rule.Action
		if rule.Group != "" {
			details["access_rule_group"] = rule.Group
		}
	}
	if user != nil {
		userID = &user.ID
		args = append(args, "user_id", user.ID, "user_role", user.Role)
		details["user_id"] = user.ID
	}
	if m.logger != nil {
		m.logger.Info("proxy request completed", args...)
	}
	if m.accessLog != nil && outcome != "admin" {
		entry := accesslog.Entry{
			Time:       startedAt.UTC(),
			RequestID:  requestID,
			Method:     r.Method,
			Host:       normalizeHost(r.Host),
			Path:       r.URL.Path,
			Status:     statusCode,
			LatencyMs:  latency.Milliseconds(),
			Bytes:      writer.BytesWritten(),
			RemoteAddr: remoteAddr,
			PeerAddr:   peerAddr,
			UserAgent:  r.UserAgent(),
			Referer:    r.Referer(),
			Outcome:    outcome,
			Reason:     reason,
			Country:    place.Country,
			ASN:        place.ASN,
			Operator:   place.Operator,
			ClientCert: clientCertName(r),
		}
		if route != nil {
			entry.ServiceID = route.ServiceID
			entry.ServiceName = route.ServiceName
			if route.OpenedByKey != nil {
				entry.KeyName = route.OpenedByKey.Name
			}
		}
		if user != nil {
			entry.UserID = &user.ID
			entry.UserEmail = user.Email
		}
		if rule != nil {
			entry.AccessRule = "#" + strconv.Itoa(rule.Index)
			if rule.Group != "" {
				entry.AccessRule += " (" + rule.Group + ")"
			}
			if rule.Name != "" {
				entry.AccessRule += " " + rule.Name
			}
		}
		m.accessLog.Record(entry)
	}
	if m.metrics != nil {
		serviceName := "unknown"
		if route != nil && strings.TrimSpace(route.ServiceName) != "" {
			serviceName = route.ServiceName
		}
		m.metrics.ObserveProxyRequest(serviceName, outcome, statusCode, latency)
	}
	if m.audit != nil && outcome == "denied" && reason != "login_required" && reason != misdirected {
		key := remoteAddr + "|" + normalizeHost(r.Host) + "|" + reason
		allowed, suppressed := m.deniedAudit.allow(key, time.Now())
		if !allowed {
			return
		}
		if suppressed > 0 {
			details["suppressed"] = suppressed
		}
		_ = m.audit.LogHTTPAccess(r.Context(), audit.HTTPAccessEvent{
			Request:      r,
			UserID:       userID,
			Action:       action,
			ResourceType: resourceType,
			ResourceID:   resourceID,
			StatusCode:   statusCode,
			Latency:      latency,
			Details:      details,
			RemoteAddr:   remoteAddr,
		})
	}
}

func (m *Manager) placeOf(address string) geoip.Place {
	addr, err := netip.ParseAddr(address)
	if err != nil || m.limits.Places == nil {
		return geoip.Place{}
	}
	return m.limits.Places.Find(addr)
}

// Without hashes the policy falls back to 'unsafe-inline' rather than serving a
// UI that cannot boot.
func withStaticSecurityHeaders(next http.Handler, scriptHashes []string) http.Handler {
	scriptSrc := "script-src 'self' 'unsafe-inline'"
	if len(scriptHashes) > 0 {
		scriptSrc = "script-src 'self' " + strings.Join(scriptHashes, " ")
	}
	csp := "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; img-src 'self' data: blob:; font-src 'self' data:; style-src 'self' 'unsafe-inline'; " + scriptSrc + "; connect-src 'self'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), interest-cohort=()")
		h.Set("Strict-Transport-Security", "max-age=63072000")
		next.ServeHTTP(w, r)
	})
}

type retryTransport struct {
	base    http.RoundTripper
	retries int
	backoff time.Duration
}

func writeBootstrapAdminHint(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(bootstrapAdminHintHTML))
}

const bootstrapAdminHintHTML = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Portlyn</title>
<style>` + visitorPageStyle + `
main{max-width:560px}
p{margin-top:16px}
code,pre{border-radius:6px;background:#212124;font-size:13px}
code{padding:2px 6px}
pre{margin:16px 0 0;padding:12px 14px;overflow-x:auto}
</style>
<main>
<h1>Portlyn is running, but the dashboard is not served here.</h1>
<p>You reached this server by IP. The setup dashboard only answers local
requests right now, so pick one of these:</p>
<pre>ssh -L 8080:127.0.0.1:8080 user@this-server</pre>
<p>Then open <code>http://localhost:8080</code> in your browser.</p>
<p>Or set <code>BOOTSTRAP_ADMIN_ALLOW_REMOTE=true</code>, restart Portlyn, and
reload this page. Turn it off again once your domain works.</p>
<p>Once DNS points at this server and a certificate is issued, use the domain
instead of the IP.</p>
</main>
`

func isBootstrapAdminHost(host string) bool {
	switch host {
	case "", "localhost", "127.0.0.1", "::1":
		return true
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return false
}

func isLocalRequestSource(r *http.Request) bool {
	if r == nil {
		return false
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		return true
	}
	return false
}

// Rebuilt from its segments rather than patched, so the result cannot come out
// protocol-relative and end up pointing at another host in a Location header.
func normalizePath(value string) string {
	segments := make([]string, 0, 8)
	for _, segment := range strings.Split(strings.ReplaceAll(strings.TrimSpace(value), `\`, "/"), "/") {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	if len(segments) == 0 {
		return "/"
	}
	return "/" + strings.Join(segments, "/")
}

func canonicalRequestPath(value string) (string, bool) {
	cleaned := strings.ReplaceAll(value, `\`, "/")
	segments := make([]string, 0, 8)
	for _, segment := range strings.Split(cleaned, "/") {
		if segment == "" {
			continue
		}
		name, _, _ := strings.Cut(segment, ";")
		if name == "." || name == ".." {
			return "", false
		}
		segments = append(segments, segment)
	}
	if len(segments) == 0 {
		return "/", true
	}
	canonical := "/" + strings.Join(segments, "/")
	if strings.HasSuffix(cleaned, "/") {
		canonical += "/"
	}
	return canonical, true
}

// setCanonicalPath merges double slashes but keeps encoded ones, apps use them
// to carry an address inside the path.
func setCanonicalPath(target *url.URL, canonical string) {
	raw := target.RawPath
	target.Path, target.RawPath = canonical, ""
	if raw == "" {
		return
	}
	if cleaned, ok := canonicalRequestPath(raw); ok {
		if decoded, err := url.PathUnescape(cleaned); err == nil {
			target.Path, target.RawPath = decoded, cleaned
		}
	}
}

func stripPathParams(value string) string {
	segments := strings.Split(value, "/")
	for i, segment := range segments {
		segments[i], _, _ = strings.Cut(segment, ";")
	}
	return strings.Join(segments, "/")
}

func (m *Manager) forwardedProto(r *http.Request) string {
	if r.TLS != nil {
		return "https"
	}
	if m.requestFromTrustedProxy(r) {
		if proto := firstForwardedValue(r.Header.Get("X-Forwarded-Proto")); proto != "" {
			return strings.ToLower(proto)
		}
	}
	return "http"
}

func (m *Manager) requestURL(r *http.Request) string {
	return m.forwardedProto(r) + "://" + r.Host + r.URL.RequestURI()
}

func (m *Manager) requestFromTrustedProxy(r *http.Request) bool {
	if r == nil || len(m.trustedProxyCIDRs) == 0 {
		return false
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addrInTrustedCIDRs(addr, m.trustedProxyCIDRs)
}

func firstForwardedValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	parts := strings.Split(value, ",")
	return strings.TrimSpace(parts[0])
}

func addrInTrustedCIDRs(addr netip.Addr, cidrs []string) bool {
	for _, raw := range cidrs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err == nil && prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func clientIPFromForwardedChain(header string, trustedCIDRs []string) (netip.Addr, bool) {
	header = strings.TrimSpace(header)
	if header == "" {
		return netip.Addr{}, false
	}
	parts := strings.Split(header, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		addr, err := parseForwardedAddr(parts[i])
		if err != nil {
			// Everything further left was written by somebody unknown.
			return netip.Addr{}, false
		}
		if !addrInTrustedCIDRs(addr, trustedCIDRs) {
			return addr, true
		}
	}
	return netip.Addr{}, false
}

// parseForwardedAddr also reads 192.0.2.1:4711 and ::ffff:192.0.2.1, some
// proxies write them like that.
func parseForwardedAddr(value string) (netip.Addr, error) {
	value = strings.TrimSpace(value)
	if withPort, err := netip.ParseAddrPort(value); err == nil {
		return withPort.Addr().Unmap(), nil
	}
	addr, err := netip.ParseAddr(value)
	return addr.Unmap(), err
}

func wantsHTML(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html")
}

func checkAddressLists(lists ...[]string) error {
	for _, value := range slices.Concat(lists...) {
		if strings.TrimSpace(value) != "" && !limits.ValidEntry(value) {
			return fmt.Errorf("%q is not an address or network", value)
		}
	}
	return nil
}

func compileAccessWindows(values []domain.AccessWindow) ([]compiledAccessWindow, error) {
	compiled := make([]compiledAccessWindow, 0, len(values))
	for _, value := range values {
		start, err := time.Parse("15:04", value.StartTime)
		if err != nil {
			return nil, fmt.Errorf("%q is not a time like 09:00", value.StartTime)
		}
		end, err := time.Parse("15:04", value.EndTime)
		if err != nil {
			return nil, fmt.Errorf("%q is not a time like 18:00", value.EndTime)
		}
		location := time.UTC
		if strings.TrimSpace(value.Timezone) != "" {
			loaded, err := time.LoadLocation(strings.TrimSpace(value.Timezone))
			if err != nil {
				return nil, fmt.Errorf("%q is not a time zone like Europe/Berlin", value.Timezone)
			}
			location = loaded
		}
		weekdays := make(map[time.Weekday]struct{}, len(value.DaysOfWeek))
		for _, day := range value.DaysOfWeek {
			weekday, ok := parseWeekday(day)
			if !ok {
				return nil, fmt.Errorf("%q is not a day of the week", day)
			}
			weekdays[weekday] = struct{}{}
		}
		compiled = append(compiled, compiledAccessWindow{
			Name:         value.Name,
			Weekdays:     weekdays,
			StartMinutes: start.Hour()*60 + start.Minute(),
			EndMinutes:   end.Hour()*60 + end.Minute(),
			Location:     location,
		})
	}
	return compiled, nil
}

func parseWeekday(value string) (time.Weekday, bool) {
	name := strings.ToLower(strings.TrimSpace(value))
	for day := time.Sunday; day <= time.Saturday; day++ {
		full := strings.ToLower(day.String())
		if name == full || name == full[:3] {
			return day, true
		}
	}
	return time.Sunday, false
}
