package http

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	stdhttp "net/http"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-playground/validator/v10"
	"gorm.io/gorm"

	"portlyn/internal/accesslog"
	"portlyn/internal/acme"
	"portlyn/internal/audit"
	"portlyn/internal/auth"
	"portlyn/internal/backup"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/locale"
	"portlyn/internal/lockdown"
	"portlyn/internal/networks"
	"portlyn/internal/observability"
	"portlyn/internal/portforward"
	"portlyn/internal/proxy"
	"portlyn/internal/rate"
	"portlyn/internal/scanner"
	"portlyn/internal/security"
	"portlyn/internal/store"
	"portlyn/internal/tunnel"
	"portlyn/internal/updatecheck"
	"portlyn/internal/wake"
)

type Server struct {
	cfg              config.Config
	logger           *slog.Logger
	db               *gorm.DB
	healthChecks     []HealthCheck
	metrics          *observability.Metrics
	validate         *validator.Validate
	auth             *auth.Service
	audit            *audit.Logger
	acme             *acme.Manager
	proxy            *proxy.Manager
	users            *store.UserStore
	apiTokens        *store.APITokenStore
	groups           *store.GroupStore
	nodes            *store.NodeStore
	clients          *store.ClientStore
	domains          *store.DomainStore
	certificates     *store.CertificateStore
	dnsProviders     *store.DNSProviderStore
	serviceGroups    *store.ServiceGroupStore
	services         *store.ServiceStore
	appSettings      *store.AppSettingsStore
	loginTokens      *store.LoginTokenStore
	auditStore       *store.AuditStore
	sessions         *store.SessionStore
	enrollmentTokens *store.NodeEnrollmentTokenStore
	auditWebhooks    *store.AuditWebhookStore
	exposureReports  *store.ExposureReportStore
	exposureScanner  *scanner.Scanner
	tunnel           *tunnel.Manager
	accessLog        *accesslog.Recorder
	updates          *updatecheck.Checker
	backups          *backup.Keeper
	appShortcuts     *store.AppShortcutStore
	webauthn         *auth.WebAuthnService
	geoip            *geoip.Lookup
	countryDatabase  *geoip.Updater
	countryUploads   *store.CountryDatabaseStore
	crowdsec         *security.CrowdSec
	crowdsecCtx      context.Context
	webhookDispatch  *audit.WebhookDispatcher
	nodeRateLimiter  rate.RateLimiter
	bootWarnings     []StatusCondition
	breakGlass       breakGlassState
	portForwards     *store.PortForwardStore
	terminals        *store.TerminalStore
	portForwarder    *portforward.Manager
	nodePolls        nodePolls
	joins            *store.JoinStore
	playNames        nameCache
	monitoring       *store.MonitorStore
	routes           sync.Mutex
	openDNSProvider  func(name string, config map[string]string) (dnsClient, error)
	nodeChanges      nodeChanges
	inContainer      bool
	lookupHost       func(ctx context.Context, host string) ([]netip.Addr, error)
	clientCerts      *store.ClientCertificateStore
	namedNetworks    *store.NamedNetworkStore
	networks         *networks.Book
	lockdown         *lockdown.Switch
	wakeSender       func(context.Context, wake.Order) (wake.Answer, error)
	containers       *containerBook
	invitations      *store.InvitationStore
	accessRequests   *store.AccessRequestStore
	dashboard        dashboardAddress
	traffic          *store.TrafficStore
	blocking         sync.Mutex
	setup            setupControl
}

func (s *Server) SetNetworkSecurity(ctx context.Context, crowdsec *security.CrowdSec) {
	s.crowdsecCtx = ctx
	s.crowdsec = crowdsec
}

func (s *Server) SetCountryDatabase(lookup *geoip.Lookup, updater *geoip.Updater) {
	s.geoip = lookup
	s.countryDatabase = updater
}

func (s *Server) SetWebhookDispatcher(dispatcher *audit.WebhookDispatcher) {
	s.webhookDispatch = dispatcher
}

func (s *Server) SetNodeRateLimiter(limiter rate.RateLimiter) {
	if limiter != nil {
		s.nodeRateLimiter = limiter
	}
}

func NewServer(
	cfg config.Config,
	logger *slog.Logger,
	db *gorm.DB,
	authService *auth.Service,
	auditLogger *audit.Logger,
	acmeManager *acme.Manager,
	proxyManager *proxy.Manager,
	userStore *store.UserStore,
	groupStore *store.GroupStore,
	nodeStore *store.NodeStore,
	clientStore *store.ClientStore,
	domainStore *store.DomainStore,
	certificateStore *store.CertificateStore,
	dnsProviderStore *store.DNSProviderStore,
	serviceGroupStore *store.ServiceGroupStore,
	serviceStore *store.ServiceStore,
	appSettingsStore *store.AppSettingsStore,
	loginTokenStore *store.LoginTokenStore,
	auditStore *store.AuditStore,
	sessionStore *store.SessionStore,
	enrollmentTokenStore *store.NodeEnrollmentTokenStore,
	auditWebhookStore *store.AuditWebhookStore,
	exposureReportStore *store.ExposureReportStore,
	exposureScanner *scanner.Scanner,
	tunnelManager *tunnel.Manager,
	webAuthnService *auth.WebAuthnService,
	metrics *observability.Metrics,
	bootWarnings []StatusCondition,
	healthChecks ...HealthCheck,
) *Server {
	if len(healthChecks) == 0 {
		healthChecks = []HealthCheck{NewDBHealthCheck(func(ctx context.Context) error {
			sqlDB, err := db.DB()
			if err != nil {
				return err
			}
			return sqlDB.PingContext(ctx)
		})}
	}
	server := &Server{
		cfg:              cfg,
		logger:           logger,
		db:               db,
		healthChecks:     healthChecks,
		metrics:          metrics,
		validate:         newRequestValidator(),
		auth:             authService,
		audit:            auditLogger,
		acme:             acmeManager,
		proxy:            proxyManager,
		users:            userStore,
		apiTokens:        store.NewAPITokenStore(db),
		portForwards:     store.NewPortForwardStore(db),
		appShortcuts:     store.NewAppShortcutStore(db),
		namedNetworks:    store.NewNamedNetworkStore(db),
		joins:            store.NewJoinStore(db),
		containers:       newContainerBook(store.NewContainerStore(db)),
		terminals:        store.NewTerminalStore(db),
		traffic:          store.NewTrafficStore(db),
		countryUploads:   store.NewCountryDatabaseStore(db),
		invitations:      store.NewInvitationStore(db),
		accessRequests:   store.NewAccessRequestStore(db),
		geoip:            geoip.NewLookup(),
		groups:           groupStore,
		nodes:            nodeStore,
		clients:          clientStore,
		domains:          domainStore,
		certificates:     certificateStore,
		dnsProviders:     dnsProviderStore,
		serviceGroups:    serviceGroupStore,
		services:         serviceStore,
		appSettings:      appSettingsStore,
		loginTokens:      loginTokenStore,
		auditStore:       auditStore,
		sessions:         sessionStore,
		enrollmentTokens: enrollmentTokenStore,
		auditWebhooks:    auditWebhookStore,
		exposureReports:  exposureReportStore,
		exposureScanner:  exposureScanner,
		tunnel:           tunnelManager,
		webauthn:         webAuthnService,
		nodeRateLimiter:  rate.NewLocalLimiter(),
		openDNSProvider:  openDNSProvider,
		bootWarnings:     append([]StatusCondition(nil), bootWarnings...),
		nodeChanges:      nodeChanges{trigger: make(chan struct{}, 1)},
		inContainer:      updatecheck.InContainer(),
		clientCerts:      store.NewClientCertificateStore(db, cfg.DataEncryptionSecrets()),
		lookupHost: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
		breakGlass: breakGlassState{
			enabled:   cfg.BreakGlassEnabled,
			token:     strings.TrimSpace(cfg.BreakGlassToken),
			expiresAt: time.Now().UTC().Add(cfg.BreakGlassTTL),
		},
	}
	server.networks = networks.NewBook(server.namedNetworks, logger)
	if auditLogger != nil {
		auditLogger.SetClientIPResolver(server.clientIPForRequest)
	}
	return server
}

func (s *Server) ProxyHandler() stdhttp.Handler {
	handler := s.proxy.Handler()
	handler = middleware.Recoverer(handler)
	handler = middleware.RequestID(handler)
	return handler
}

func (s *Server) SyncProxyState(ctx context.Context) error {
	return s.proxy.SyncAllServicesFromDB(ctx)
}

func (s *Server) Router() stdhttp.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(s.traceContextMiddleware)
	r.Use(s.securityHeadersMiddleware)
	r.Use(s.requestBodyLimitMiddleware)
	r.Use(s.csrfMiddleware)
	r.Use(s.accessLogMiddleware("api"))
	r.Use(middleware.Timeout(30 * time.Second))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   s.cfg.AllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type", "X-CSRF-Token", "X-Refresh-Token"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	r.Get("/livez", s.handleLivez)
	r.Get("/readyz", s.handleReadyz)
	r.Get("/healthz", s.handleHealthz)
	r.Get("/install.sh", s.handleInstallScript)
	r.Get("/install.ps1", s.handleInstallPowerShell)
	r.Get("/metrics", func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if s.metrics == nil {
			writeErrorRequest(w, r, stdhttp.StatusNotFound, "metrics_disabled", "metrics are not configured")
			return
		}
		if !s.cfg.MetricsPublic {
			user, _, _, err := s.auth.AuthenticateRequest(r.Context(), r)
			if err != nil || user == nil || !user.Active || user.Role != domain.RoleAdmin {
				writeErrorRequest(w, r, stdhttp.StatusUnauthorized, "unauthorized", "admin authentication required")
				return
			}
		}
		s.metrics.Handler().ServeHTTP(w, r)
	})

	r.Route("/api/v1", func(r chi.Router) {
		r.Post("/auth/login", s.handleLogin)
		r.Post("/auth/break-glass/login", s.handleBreakGlassLogin)
		r.Post("/auth/rescue", s.handleRescue)
		r.Post("/auth/request-otp", s.handleRequestOTP)
		r.Post("/auth/verify-otp", s.handleVerifyOTP)
		r.Post("/auth/verify-mfa", s.handleVerifyMFA)
		r.Post("/auth/passkey/begin-login", s.handleBeginPasskeyLogin)
		r.Post("/auth/passkey/finish-login", s.handleFinishPasskeyLogin)
		r.Post("/auth/refresh", s.handleRefreshSession)
		r.Post("/auth/logout", s.handleLogoutSession)
		r.Get("/auth/oidc/start", s.handleOIDCStart)
		r.Get("/auth/oidc/callback", s.handleOIDCCallback)
		r.Get("/auth/config", s.handleAuthConfig)
		r.Get("/client-certificates/file", s.handleClientCertificateFile)
		r.Post("/auth/invitation/open", s.handleOpenInvitation)
		r.Post("/auth/invitation/accept", s.handleAcceptInvitation)
		r.Post("/auth/invitation/passkey/begin", s.handleBeginInvitationPasskey)
		r.Post("/auth/invitation/passkey/finish", s.handleFinishInvitationPasskey)
		r.Post("/nodes/enroll", s.handleEnrollNode)
		r.Post("/nodes/{id}/heartbeat", s.handleHeartbeatNode)
		r.Post("/nodes/{id}/wg-bootstrap", s.handleNodeSelfBootstrap)
		r.Get("/nodes/{id}/tunnel-targets", s.handleNodeTunnelTargets)
		r.Post("/nodes/{id}/containers", s.handleReportContainers)
		r.Get("/route-auth/service/{id}", s.handleGetRouteAuthService)
		r.Post("/join", s.handleJoin)
		r.Post("/route-auth/pin", s.handleRoutePIN)
		r.Post("/route-auth/request-email-code", s.handleRouteRequestEmailCode)
		r.Post("/route-auth/verify-email-code", s.handleRouteVerifyEmailCode)

		r.Group(func(r chi.Router) {
			r.Use(s.auth.RequireAuth)
			r.Use(s.auth.RequireBootstrapComplete)
			r.Get("/me", s.handleMe)

			r.Group(func(r chi.Router) {
				r.Use(auth.RejectAPIToken)
				r.Post("/me/account-setup", s.handleCompleteAccountSetup)
				r.Post("/me/password", s.handleChangeOwnPassword)
				r.Put("/me/language", s.handleSetMyLanguage)
				r.Get("/me/apps", s.handleMyApps)
				r.Put("/me/apps/{id}/pin", s.handlePinMyApp)
				r.Post("/me/apps/{id}/opened", s.handleOpenedMyApp)
				r.Get("/me/ports", s.handleMyPorts)
				r.Post("/me/ports/{id}/join", s.handleJoinMyPort)
				r.Get("/me/mfa", s.handleGetMyMFAStatus)
				r.Get("/me/connections", s.handleListMyConnections)
				r.Post("/me/connections/{id}", s.handleConnectProvider)
				r.Delete("/me/connections/{id}", s.handleDisconnectProvider)
				r.Post("/me/mfa/setup", s.handleBeginMyMFASetup)
				r.Post("/me/mfa/enable", s.handleEnableMyMFA)
				r.Post("/me/mfa/disable", s.handleDisableMyMFA)
				r.Post("/me/mfa/recovery-codes", s.handleRegenerateMyRecoveryCodes)
				r.Post("/me/bootstrap/dismiss", s.handleDismissBootstrap)
				r.Get("/sessions", s.handleListMySessions)
				r.Delete("/sessions/{id}", s.handleRevokeMySession)
				r.Post("/sessions/revoke-all", s.handleRevokeAllMySessions)
				r.Post("/route-auth/session-bridge-token", s.handleCreateSessionBridgeToken)

				r.Get("/me/passkeys", s.handleListPasskeys)
				r.Post("/me/passkeys/begin-registration", s.handleBeginPasskeyRegistration)
				r.Post("/me/passkeys/finish-registration", s.handleFinishPasskeyRegistration)
				r.Delete("/me/passkeys/{id}", s.handleDeletePasskey)

				r.Get("/me/access-requests", s.handleListOwnAccessRequests)
				r.Post("/me/access-requests", s.handleAskForAccess)
				r.Get("/me/devices", s.handleListMyDevices)
				r.Post("/me/devices", s.handleAddMyDevice)
				r.Patch("/me/devices/{id}", s.handleRenameMyDevice)
				r.Post("/me/devices/{id}/rotate", s.handleRotateMyDevice)
				r.Delete("/me/devices/{id}", s.handleRemoveMyDevice)
			})

			r.Get("/services", s.handleListServices)

			r.Group(func(r chi.Router) {
				r.Use(auth.RequireRole(domain.RoleAdmin))
				r.Use(s.setupLockMiddleware)
				r.Use(s.nodeChangeMiddleware)
				r.Get("/setup-file", s.handleGetSetup)
				r.Get("/setup-file/export", s.handleExportSetup)
				r.Post("/setup-file/apply", s.handleApplySetup)
				r.Get("/nodes", s.handleListNodes)
				r.Get("/nodes/{id}", s.handleGetNode)
				r.Get("/domains", s.handleListDomains)
				r.Get("/domains/dns", s.handleListDomainDNS)
				r.Get("/domains/lookup", s.handleLookupName)
				r.Get("/domains/{id}", s.handleGetDomain)
				r.Get("/certificates", s.handleListCertificates)
				r.Get("/certificates/{id}", s.handleGetCertificate)
				r.Get("/dns-providers", s.handleListDNSProviders)
				r.Get("/dns-providers/types", s.handleListDNSProviderTypes)
				r.Get("/dns-providers/{id}", s.handleGetDNSProvider)
				r.Get("/services/{id}", s.handleGetService)
				r.Get("/services/{id}/last-denials", s.handleListServiceDenials)
				r.Get("/services/{id}/uptime", s.handleServiceUptime)
				r.Post("/services/{id}/explain", s.handleExplainServiceAccess)
				r.Get("/access-logs", s.handleListAccessLogs)
				r.Get("/access-logs/export", s.handleExportAccessLogs)
				r.Get("/traffic", s.handleTraffic)
				r.Get("/traffic/refused", s.handleTrafficRefused)
				r.Post("/blocked-addresses", s.handleBlockAddress)
				r.Delete("/blocked-addresses", s.handleUnblockAddress)
				r.Get("/settings/request-log", s.handleGetRequestLogSettings)
				r.Patch("/settings/request-log", s.handleUpdateRequestLogSettings)
				r.Get("/audit-logs", s.handleListAuditLogs)
				r.Get("/audit-logs/verify", s.handleVerifyAuditChain)
				r.Get("/settings/auth", s.handleGetAuthSettings)
				r.Patch("/settings/auth", s.handleUpdateAuthSettings)
				r.Post("/settings/auth/test-email", s.handleSendTestEmail)
				r.Get("/settings/alerts", s.handleGetAlertSettings)
				r.Patch("/settings/alerts", s.handleUpdateAlertSettings)
				r.Post("/settings/alerts/test", s.handleTestAlerts)
				r.Get("/settings/network", s.handleGetNetworkSettings)
				r.Patch("/settings/network", s.handleUpdateNetworkSettings)
				r.Post("/settings/network/country-database/update", s.handleUpdateCountryDatabase)
				r.Post("/settings/network/country-database/upload", s.handleUploadCountryDatabase)
				r.Delete("/settings/network/country-database/upload", s.handleForgetCountryDatabaseUpload)
				r.Get("/geo/lookup", s.handleGeoLookup)
				r.Get("/geo/operators", s.handleGeoOperators)
				r.Post("/geo/check", s.handleGeoCheck)
				r.Get("/settings/https", s.handleGetHTTPSSettings)
				r.Patch("/settings/https", s.handleUpdateHTTPSSettings)
				r.Get("/networks", s.handleListNamedNetworks)
				r.Post("/networks", s.handleCreateNamedNetwork)
				r.Patch("/networks/{id}", s.handleUpdateNamedNetwork)
				r.Delete("/networks/{id}", s.handleDeleteNamedNetwork)
				r.Get("/system/lockdown", s.handleGetLockdown)
				r.Put("/system/lockdown", s.handleSetLockdown)
				r.Get("/system/overview", s.handleSystemOverview)
				r.Get("/system/update", s.handleUpdateStatus)
				r.Get("/system/backups", s.handleListBackups)
				r.With(auth.RejectAPIToken).Post("/system/backup", s.handleDownloadBackup)
				r.Get("/system/security-alerts", s.handleSecurityAlerts)
				r.Get("/security/rotation/status", s.handleRotationStatus)
				r.Post("/security/rotation/data-key/reencrypt", s.handleReencryptDataKey)
				r.Get("/api-tokens", s.handleListAPITokens)
				r.Post("/api-tokens", s.handleCreateAPIToken)
				r.Delete("/api-tokens/{id}", s.handleRevokeAPIToken)
				r.Get("/users", s.handleListUsers)
				r.Get("/users/{id}", s.handleGetUser)
				r.Post("/users", s.handleCreateUser)
				r.Patch("/users/{id}", s.handleUpdateUser)
				r.Delete("/users/{id}", s.handleDeleteUser)
				r.Post("/users/{id}/mfa/reset", s.handleResetUserMFA)
				r.Get("/users/{id}/sessions", s.handleListUserSessions)
				r.Delete("/users/{id}/sessions/{sessionId}", s.handleRevokeUserSession)
				r.Post("/users/{id}/sessions/revoke-all", s.handleRevokeAllUserSessions)
				r.Get("/users/{id}/services", s.handleListUserServices)
				r.Put("/services/{id}/people/{userId}", s.handleAddServicePerson)
				r.Delete("/services/{id}/people/{userId}", s.handleRemoveServicePerson)
				r.Get("/invitations", s.handleListInvitations)
				r.Post("/invitations", s.handleCreateInvitation)
				r.Post("/invitations/{id}/renew", s.handleRenewInvitation)
				r.Delete("/invitations/{id}", s.handleDeleteInvitation)
				r.Get("/access-requests", s.handleListAccessRequests)
				r.Post("/access-requests/{id}/allow", s.handleAllowAccessRequest)
				r.Post("/access-requests/{id}/refuse", s.handleRefuseAccessRequest)
				r.Get("/groups", s.handleListGroups)
				r.Get("/groups/{id}", s.handleGetGroup)
				r.Post("/groups", s.handleCreateGroup)
				r.Patch("/groups/{id}", s.handleUpdateGroup)
				r.Delete("/groups/{id}", s.handleDeleteGroup)
				r.Post("/groups/{id}/members", s.handleAddGroupMember)
				r.Delete("/groups/{id}/members/{userId}", s.handleDeleteGroupMember)
				r.Get("/service-groups", s.handleListServiceGroups)
				r.Get("/service-groups/{id}", s.handleGetServiceGroup)
				r.Post("/service-groups", s.handleCreateServiceGroup)
				r.Patch("/service-groups/{id}", s.handleUpdateServiceGroup)
				r.Delete("/service-groups/{id}", s.handleDeleteServiceGroup)
				r.Post("/service-groups/{id}/services", s.handleAddServiceGroupService)
				r.Delete("/service-groups/{id}/services/{serviceId}", s.handleDeleteServiceGroupService)
				r.Post("/nodes", s.handleCreateNode)
				r.Patch("/nodes/{id}", s.handleUpdateNode)
				r.Delete("/nodes/{id}", s.handleDeleteNode)

				r.Post("/domains", s.handleCreateDomain)
				r.Put("/domains", s.handleUpsertDomain)
				r.Patch("/domains/{id}", s.handleUpdateDomain)
				r.Delete("/domains/{id}", s.handleDeleteDomain)
				r.Post("/domains/{id}/dns", s.handleCreateDomainRecords)

				r.Post("/certificates", s.handleCreateCertificate)
				r.Post("/certificates/import", s.handleImportCertificate)
				r.Patch("/certificates/{id}", s.handleUpdateCertificate)
				r.Delete("/certificates/{id}", s.handleDeleteCertificate)
				r.Post("/certificates/{id}/retry", s.handleRetryCertificate)
				r.Post("/certificates/{id}/renew", s.handleRenewCertificate)
				r.Post("/certificates/{id}/sync-status", s.handleSyncCertificateStatus)
				r.Post("/certificates/{id}/import-pem", s.handleImportCertificatePEM)
				r.Post("/dns-providers", s.handleCreateDNSProvider)
				r.Patch("/dns-providers/{id}", s.handleUpdateDNSProvider)
				r.Delete("/dns-providers/{id}", s.handleDeleteDNSProvider)
				r.Post("/dns-providers/{id}/test", s.handleTestDNSProvider)

				r.Post("/services", s.handleCreateService)
				r.Put("/services", s.handleUpsertService)
				r.Patch("/services/{id}", s.handleUpdateService)
				r.Delete("/services/{id}", s.handleDeleteService)
				r.Get("/containers", s.handleListContainers)
				r.Put("/containers/hidden", s.handleHideContainer)
				r.Put("/containers/labels", s.handleAllowContainerLabels)
				r.Get("/node-enrollment-tokens", s.handleListNodeEnrollmentTokens)
				r.Post("/node-enrollment-tokens", s.handleCreateNodeEnrollmentToken)
				r.Delete("/node-enrollment-tokens/{id}", s.handleDeleteNodeEnrollmentToken)

				r.Get("/tunnel/settings", s.handleGetTunnelSettings)
				r.Patch("/tunnel/settings", s.handleUpdateTunnelSettings)
				r.Delete("/nodes/{id}/wg-tunnel", s.handleRevokeNodeTunnel)

				r.Get("/clients", s.handleListClients)
				r.Post("/clients", s.handleCreateClient)
				r.Patch("/clients/{id}", s.handleUpdateClient)
				r.Post("/clients/{id}/rotate", s.handleRotateClient)
				r.Delete("/clients/{id}", s.handleDeleteClient)

				r.Get("/terminal-sessions", s.handleListTerminalSessions)
				r.Delete("/terminal-sessions/{id}", s.handleEndTerminalSession)
				r.Get("/services/{id}/host-keys", s.handleListHostKeys)
				r.Delete("/services/{id}/host-keys", s.handleForgetHostKeys)
				r.Get("/port-forwards", s.handleListPortForwards)
				r.Post("/port-forwards", s.handleCreatePortForward)
				r.Get("/port-forwards/{id}", s.handleGetPortForward)
				r.Patch("/port-forwards/{id}", s.handleUpdatePortForward)
				r.Delete("/port-forwards/{id}", s.handleDeletePortForward)
				r.Get("/port-forwards/games", s.handleListGames)
				r.Get("/join-links", s.handleListJoinLinks)
				r.Post("/join-links", s.handleCreateJoinLink)
				r.Patch("/join-links/{id}", s.handleUpdateJoinLink)
				r.Delete("/join-links/{id}", s.handleDeleteJoinLink)
				r.Patch("/join-links/{id}/guests/{guestId}", s.handleUpdateJoinGuest)

				r.Post("/services/{id}/magic-link", s.handleIssueMagicLink)
				r.Get("/services/{id}/links", s.handleListSharedLinks)
				r.Post("/services/{id}/links", s.handleCreateSharedLink)
				r.Delete("/services/{id}/links/{linkId}", s.handleEndSharedLink)
				r.Get("/services/{id}/visits", s.handleListVisits)
				r.Delete("/services/{id}/visits/{visitId}", s.handleEndVisit)

				r.Get("/services/{id}/keys", s.handleListServiceKeys)
				r.Post("/services/{id}/keys", s.handleCreateServiceKey)
				r.Delete("/services/{id}/keys/{keyId}", s.handleDeleteServiceKey)

				r.Get("/client-certificates", s.handleListClientCertificates)
				r.Post("/client-certificates", s.handleCreateClientCertificate)
				r.Post("/client-certificates/{id}/revoke", s.handleRevokeClientCertificate)
				r.Get("/client-authorities", s.handleListClientAuthorities)
				r.Post("/client-authorities", s.handleCreateClientAuthority)
				r.Delete("/client-authorities/{id}", s.handleDeleteClientAuthority)
				r.Post("/services/{id}/targets/{targetId}/wake", s.handleWakeTarget)
				r.Get("/mac-address", s.handleFindMAC)

				r.Get("/sign-in-providers", s.handleListSignInProviders)
				r.Post("/sign-in-providers", s.handleCreateSignInProvider)
				r.Put("/sign-in-providers/{id}", s.handleUpdateSignInProvider)
				r.Delete("/sign-in-providers/{id}", s.handleDeleteSignInProvider)
				r.Post("/sign-in-providers/{id}/test", s.handleTestSignInProvider)

				r.Get("/audit-webhooks", s.handleListAuditWebhooks)
				r.Post("/audit-webhooks", s.handleCreateAuditWebhook)
				r.Patch("/audit-webhooks/{id}", s.handleUpdateAuditWebhook)
				r.Delete("/audit-webhooks/{id}", s.handleDeleteAuditWebhook)
				r.Post("/audit-webhooks/{id}/test", s.handleTestAuditWebhook)
				r.Post("/audit-webhooks/{id}/rotate-secret", s.handleRotateAuditWebhookSecret)

				r.Get("/exposure-reports", s.handleListExposureReports)
				r.Get("/exposure-reports/{id}", s.handleGetExposureReport)
				r.Post("/services/{id}/exposure-scan", s.handleRunExposureScan)
				r.Post("/services/{id}/redeploy", s.handleRedeployService)
			})
		})
	})

	return r
}

func (s *Server) handleLogin(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req loginRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}

	result, err := s.auth.Login(r.Context(), req.Email, req.Password, s.requestMeta(r))
	if err != nil {
		_ = s.audit.LogRequest(r.Context(), r, nil, "login_failed", "auth", nil, map[string]any{"email": req.Email, "method": "password"})
		if errors.Is(err, auth.ErrInvalidCredentials) {
			writeErrorRequest(w, r, stdhttp.StatusUnauthorized, "invalid_credentials", "invalid email or password")
			return
		}
		if errors.Is(err, auth.ErrLocalLoginDisabled) {
			writeErrorRequest(w, r, stdhttp.StatusForbidden, "local_login_disabled", "password login is disabled; sign in with SSO")
			return
		}
		if errors.Is(err, auth.ErrRateLimited) {
			writeErrorRequest(w, r, stdhttp.StatusTooManyRequests, "rate_limited", "too many login attempts")
			return
		}
		if errors.Is(err, auth.ErrInactiveUser) {
			writeErrorRequest(w, r, stdhttp.StatusForbidden, "inactive_user", "user account is inactive")
			return
		}
		if errors.Is(err, auth.ErrMFASetupRequired) {
			writeErrorRequest(w, r, stdhttp.StatusForbidden, "mfa_setup_required", "admin mfa is required before this account can sign in")
			return
		}
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, &result.User.ID, "login_succeeded", "auth", nil, map[string]any{"email": result.User.Email, "method": "password"})
	s.writeLoginResult(w, r, result)
}

func (s *Server) handleMe(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeErrorRequest(w, r, stdhttp.StatusUnauthorized, "unauthorized", "missing auth context")
		return
	}
	s.closeTemporaryHost(r, user)
	dismissed := false
	var providerID *uint
	if session, ok := auth.SessionFromContext(r.Context()); ok && session != nil {
		dismissed = session.BootstrapDismissed
		providerID = session.ProviderID
	}
	response := struct {
		*domain.User
		BootstrapRequired  bool  `json:"bootstrap_required"`
		BootstrapDismissed bool  `json:"bootstrap_dismissed"`
		MFARequiredForRole bool  `json:"mfa_required_for_role"`
		SignInProviderID   *uint `json:"sign_in_provider_id"`
	}{
		User:               s.withFreshLanguage(r.Context(), user),
		BootstrapRequired:  s.auth.BootstrapRequired(r.Context(), user),
		BootstrapDismissed: dismissed,
		MFARequiredForRole: s.auth.MFARequiredForUser(r.Context(), user),
		SignInProviderID:   providerID,
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) handleDismissBootstrap(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	session, ok := auth.SessionFromContext(r.Context())
	if !ok || session == nil {
		writeErrorRequest(w, r, stdhttp.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	if user == nil {
		writeErrorRequest(w, r, stdhttp.StatusUnauthorized, "unauthorized", "missing auth context")
		return
	}
	if !user.MustChangePassword && s.auth.MFARequiredForUser(r.Context(), user) && !user.MFAEnabled && !s.auth.UserHasPasskey(r.Context(), user.ID) {
		writeErrorRequest(w, r, stdhttp.StatusForbidden, "mfa_required", "mfa enrollment is required and cannot be dismissed")
		return
	}
	if err := s.sessions.MarkBootstrapDismissed(r.Context(), session.ID, time.Now().UTC()); err != nil {
		s.internalError(w, err)
		return
	}
	session.BootstrapDismissed = true
	_ = s.audit.LogRequest(r.Context(), r, &user.ID, "bootstrap_dismissed", "user", &user.ID, nil)
	writeJSON(w, stdhttp.StatusOK, map[string]any{"bootstrap_dismissed": true})
}

func (s *Server) decodeAndValidate(w stdhttp.ResponseWriter, r *stdhttp.Request, target any) bool {
	if err := decodeStrictJSON(r, target); err != nil {
		code := "invalid_json"
		if errors.As(err, new(textError)) {
			code = "validation_error"
		}
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, code, describeJSONError(err))
		return false
	}
	if err := s.validate.Struct(target); err != nil {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "validation_error", formatValidationError(err))
		return false
	}
	return true
}

func newRequestValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(field reflect.StructField) string {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			return field.Name
		}
		return name
	})
	return v
}

func formatValidationError(err error) string {
	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) || len(verrs) == 0 {
		return "request validation failed"
	}
	fields := make([]string, 0, len(verrs))
	for _, fe := range verrs {
		if fe.Field() == "name" && fe.Tag() == "hostname_rfc1123" && strings.Contains(fmt.Sprint(fe.Value()), "*") {
			return "wildcard hostnames are not supported; add the base domain and create a wildcard certificate for it"
		}
		fields = append(fields, fe.Field())
	}
	return "invalid or missing fields: " + strings.Join(fields, ", ")
}

func (s *Server) parseIDParam(w stdhttp.ResponseWriter, r *stdhttp.Request, key string) (uint, bool) {
	rawID := chi.URLParam(r, key)
	id, err := strconv.ParseUint(strings.TrimSpace(rawID), 10, strconv.IntSize)
	if err != nil {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "invalid_id", "resource id must be a positive integer")
		return 0, false
	}
	return uint(id), true
}

func (s *Server) handleStoreError(w stdhttp.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, stdhttp.StatusNotFound, "not_found", "resource not found")
		return
	}
	if errors.Is(err, store.ErrInUse) {
		writeError(w, stdhttp.StatusConflict, "in_use", err.Error())
		return
	}
	s.internalError(w, err)
}

// handleWriteError answers a name that is already taken with the given sentence.
func (s *Server) handleWriteError(w stdhttp.ResponseWriter, err error, taken string) {
	if errors.Is(err, store.ErrConflict) {
		writeError(w, stdhttp.StatusConflict, "already_exists", taken)
		return
	}
	s.handleStoreError(w, err)
}

func (s *Server) internalError(w stdhttp.ResponseWriter, err error) {
	s.logger.Error("request failed", "error", err)
	if trouble := store.Trouble(err); trouble != "" {
		writeError(w, stdhttp.StatusServiceUnavailable, "database_unavailable", trouble)
		return
	}
	writeError(w, stdhttp.StatusInternalServerError, "internal_error", "an internal error occurred")
}

func (s *Server) pingDB(ctx context.Context) error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

func (s *Server) loadNode(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Node, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.nodes.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func (s *Server) handleAuthConfig(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	config := s.auth.CurrentAuthConfig(r.Context())
	config["passkeys_here"] = s.passkeysHere(r)
	writeJSON(w, stdhttp.StatusOK, config)
}

func (s *Server) requestMeta(r *stdhttp.Request) auth.RequestMetadata {
	return auth.RequestMetadata{
		RemoteAddr: s.clientIPForRequest(r),
		UserAgent:  r.UserAgent(),
		Language:   locale.Of(r),
	}
}

func (s *Server) loadUser(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.User, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.users.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func (s *Server) loadDomain(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Domain, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.domains.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func (s *Server) loadCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Certificate, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.certificates.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func (s *Server) loadDNSProvider(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.DNSProvider, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.dnsProviders.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func (s *Server) loadService(w stdhttp.ResponseWriter, r *stdhttp.Request) (*domain.Service, bool) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return nil, false
	}
	item, err := s.services.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return nil, false
	}
	return item, true
}

func normalizeHostname(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func (s *Server) currentUserID(r *stdhttp.Request) *uint {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		return nil
	}
	return &user.ID
}
