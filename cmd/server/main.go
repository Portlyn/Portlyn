package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/redis/go-redis/v9"

	"portlyn/internal/acme"
	"portlyn/internal/audit"
	"portlyn/internal/auth"
	"portlyn/internal/backup"
	"portlyn/internal/clientcert"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	apihttp "portlyn/internal/http"
	"portlyn/internal/limits"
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
	"portlyn/internal/webterm"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "backup":
			if err := runBackup(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "backup:", err)
				os.Exit(1)
			}
			return
		case "restore":
			if err := runRestore(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "restore:", err)
				os.Exit(1)
			}
			return
		case "rescue":
			if err := runRescue(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "rescue:", err)
				os.Exit(1)
			}
			return
		case "init":
			if err := runInitWizard(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "init failed:", err)
				os.Exit(1)
			}
			return
		case "version", "--version", "-v":
			fmt.Println("portlyn", version)
			return
		case "settings":
			if err := runSettingsSubcommand(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "settings:", err)
				os.Exit(1)
			}
			return
		case "export", "apply", "import":
			if err := runSetupSubcommand(os.Args[1], os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, os.Args[1]+":", err)
				os.Exit(1)
			}
			return
		case "doctor":
			if err := runDoctor(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "token":
			if err := runTokenSubcommand(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "token:", err)
				os.Exit(1)
			}
			return
		case "lockdown":
			if err := runLockdown(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "lockdown:", err)
				os.Exit(1)
			}
			return
		case "audit":
			if err := runAuditSubcommand(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "audit:", err)
				os.Exit(1)
			}
			return
		case "migrate":
			if err := runMigrateSubcommand(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "migrate:", err)
				os.Exit(1)
			}
			return
		case "config":
			if len(os.Args) > 2 && os.Args[2] == "check" {
				if err := runDoctor(os.Args[3:]); err != nil {
					fmt.Fprintln(os.Stderr, err)
					os.Exit(1)
				}
				return
			}
			fmt.Fprintln(os.Stderr, "usage: portlyn config check")
			os.Exit(1)
			return
		case "update":
			if err := runUpdate(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "update:", err)
				os.Exit(1)
			}
			return
		case "verify-release":
			if err := runVerifyRelease(os.Args[2:]); err != nil {
				fmt.Fprintln(os.Stderr, "verify-release:", err)
				os.Exit(1)
			}
			fmt.Println("release verification succeeded")
			return
		case "help", "--help", "-h":
			printUsage()
			return
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q", os.Args[1])
			fmt.Fprintln(os.Stderr)
			printUsageTo(os.Stderr)
			os.Exit(2)
		}
	}
	cfg, err := config.LoadForStart()
	if err != nil {
		printStartProblem(os.Stderr, cfg, err)
		os.Exit(1)
	}
	// Compose files up to 1.7 set APP_VERSION=docker, which hides the real one.
	if cfg.AppVersion == "" || cfg.AppVersion == "dev" || cfg.AppVersion == "docker" {
		cfg.AppVersion = version
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)
	metrics := observability.NewMetrics()

	db, err := store.NewDatabase(cfg)
	if err != nil {
		logger.Error("failed to initialize database", "error", err)
		os.Exit(1)
	}

	if cfg.KeysMade && db.Migrator().HasTable("users") {
		_ = os.Remove(config.KeysPath())
		logger.Error("this database belongs to a hub with other keys; set them before you start it, they are in its .env file or in a backup")
		os.Exit(1)
	}
	if snapshot, err := store.SnapshotBeforeMigration(context.Background(), db, cfg.DatabasePath, time.Now()); err != nil {
		logger.Warn("failed to copy the database before the update", "error", err)
	} else if snapshot != "" {
		logger.Info("copied the database before the update", "file", snapshot)
	}
	if err := store.Migrate(context.Background(), db); err != nil {
		logger.Error("failed to migrate database", "error", err)
		os.Exit(1)
	}
	cfg = firstStart(cfg, db, logger)

	userStore := store.NewUserStore(db)
	groupStore := store.NewGroupStore(db)
	nodeStore := store.NewNodeStore(db)
	clientStore := store.NewClientStore(db)
	domainStore := store.NewDomainStore(db)
	certificateStore := store.NewCertificateStore(db)
	dnsProviderStore := store.NewDNSProviderStore(db)
	serviceGroupStore := store.NewServiceGroupStore(db)
	serviceStore := store.NewServiceStore(db)
	routingStore := store.NewRoutingStore(db)
	loginTokenStore := store.NewLoginTokenStore(db)
	auditStore := store.NewAuditStore(db, []byte(cfg.AuditHMACSecret))
	go verifyAuditLog(auditStore, logger)
	appSettingsStore := store.NewAppSettingsStore(db)
	appSettingsStore.SetDataEncryptionSecrets(cfg.DataEncryptionSecrets())
	sessionStore := store.NewSessionStore(db)
	nodeEnrollmentTokenStore := store.NewNodeEnrollmentTokenStore(db)

	if migrated, err := loginTokenStore.MigratePlainTokens(context.Background()); err != nil {
		logger.Error("failed to migrate legacy login tokens", "error", err)
		os.Exit(1)
	} else if migrated > 0 {
		logger.Info("migrated legacy login tokens", "updated", migrated)
	}

	if migrated, err := appSettingsStore.MigrateStoredSecrets(context.Background()); err != nil {
		logger.Error("failed to migrate encrypted app settings", "error", err)
		os.Exit(1)
	} else if migrated > 0 {
		logger.Info("migrated app settings secrets", "updated", migrated)
	}

	var redisClient *redis.Client
	bootWarnings := make([]apihttp.StatusCondition, 0)
	if cfg.RedisURL != "" {
		options, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			logger.Error("invalid redis url", "error", err)
			os.Exit(1)
		}
		redisClient = redis.NewClient(options)
		if err := redisClient.Ping(context.Background()).Err(); err != nil {
			logger.Warn("redis unavailable, falling back to local-only caches and rate limits", "error", err)
			bootWarnings = append(bootWarnings, apihttp.StatusCondition{
				Name:      "redis",
				Scope:     "cluster",
				Level:     apihttp.HealthLevelWarn,
				Summary:   "redis unavailable; running with local-only fallbacks",
				Reason:    "redis_fallback",
				CheckedAt: time.Now().UTC(),
			})
			redisClient = nil
		}
	}

	if err := appSettingsStore.SeedDefaults(context.Background(), cfg); err != nil {
		logger.Error("failed to seed app settings", "error", err)
		os.Exit(1)
	}
	useStoredAddress(context.Background(), &cfg, appSettingsStore)
	if drifts, err := appSettingsStore.DetectEnvDrift(context.Background(), cfg); err != nil {
		logger.Warn("env drift detection failed", "error", err)
	} else {
		for _, d := range drifts {
			logger.Warn("env value differs from stored setting (DB wins; run 'portlyn settings sync' to apply env)",
				"field", d.Field, "env", d.EnvValue, "db", d.DBValue)
		}
		if cfg.RequireMFAForAdminsFixed {
			if settings, sErr := appSettingsStore.Get(context.Background()); sErr == nil && !settings.RequireMFAForAdmins {
				settings.RequireMFAForAdmins = true
				if err := appSettingsStore.Upsert(context.Background(), settings); err != nil {
					logger.Error("the second factor for admins could not be turned on as REQUIRE_MFA_FOR_ADMINS demands", "error", err)
					os.Exit(1)
				}
				logger.Info("turned on the second factor for admins because REQUIRE_MFA_FOR_ADMINS=true")
			}
		}
	}
	authService, err := auth.NewService(
		userStore,
		groupStore,
		loginTokenStore,
		sessionStore,
		appSettingsStore,
		cfg.JWTSigningSecret,
		cfg.SessionBridgeSecret,
		cfg.OIDCStateSecret,
		cfg.MFAEncryptionSecret,
		cfg.JWTIssuer,
		cfg.FrontendBaseURL,
		cfg.TokenTTL,
		cfg.RefreshTokenTTL,
		cfg.OIDC,
		cfg.OTP,
		cfg.RouteAuthTTL,
		cfg.AuthRateLimit,
		cfg.AuthCacheTTL,
		cfg.AllowInsecureDevMode,
		metrics,
	)
	if err != nil {
		logger.Error("failed to initialize auth service", "error", err)
		os.Exit(1)
	}
	if redisClient != nil {
		authService.SetRateLimiter(rate.NewRedisLimiter(redisClient, "portlyn:auth:ratelimit"))
		authService.SetAuthCache(auth.NewRedisAuthCache(redisClient, "portlyn:auth:cache"))
	}
	authService.SetAPITokenStore(store.NewAPITokenStore(db))
	authService.SetVisitStore(store.NewVisitStore(db))
	authService.SetServiceKeyStore(store.NewServiceKeyStore(db))
	signInProviderStore := store.NewSignInProviderStore(db, cfg.DataEncryptionSecrets())
	if _, err := signInProviderStore.EncryptSecrets(context.Background()); err != nil {
		logger.Error("failed to encrypt the secrets of sign-in providers", "error", err)
		os.Exit(1)
	}
	authService.SetSignInProviderStore(signInProviderStore)
	if err := authService.SeedInitialAdmin(context.Background(), cfg.AdminEmail, cfg.AdminPassword); err != nil {
		logger.Error("failed to seed admin user", "error", err)
		os.Exit(1)
	}
	if err := authService.SeedUserIfMissing(context.Background(), cfg.ViewerEmail, cfg.ViewerPassword, "viewer"); err != nil {
		logger.Error("failed to seed viewer user", "error", err)
		os.Exit(1)
	}

	seedDNSProviderFromEnv(context.Background(), cfg, dnsProviderStore, logger)

	acmeManager, err := acme.NewManager(cfg, db, certificateStore, domainStore, dnsProviderStore, metrics)
	if err != nil {
		logger.Error("failed to initialize tls manager", "error", err)
		os.Exit(1)
	}
	if migrationSummary, err := acmeManager.MigrateStoredSecrets(context.Background()); err != nil {
		logger.Error("failed to migrate certificate secrets", "error", err)
		os.Exit(1)
	} else if migrationSummary.CertMagicPrivateKeys > 0 || migrationSummary.StoredTLSPrivateKeys > 0 {
		logger.Info(
			"migrated certificate secrets",
			"certmagic_private_keys", migrationSummary.CertMagicPrivateKeys,
			"stored_tls_private_keys", migrationSummary.StoredTLSPrivateKeys,
		)
	}
	auditSink := audit.NewAsyncSink(auditStore, cfg.AuditBufferSize, cfg.AuditBatchSize, cfg.AuditFlushInterval, cfg.AuditDropPolicy, logger)
	auditLogger := audit.NewLogger(auditSink)
	auditWebhookStore := store.NewAuditWebhookStore(db)
	auditWebhookStore.SetDataEncryptionSecrets(cfg.DataEncryptionSecrets())
	webhookDispatcher := audit.NewWebhookDispatcher(auditWebhookStore, cfg.AuditWebhookAllowPrivateTargets)
	auditLogger.SetWebhookDispatcher(webhookDispatcher)
	acmeManager.SetStatusChangeHook(func(ctx context.Context, cert *domain.Certificate, previousStatus string) {
		certID := cert.ID
		_ = auditLogger.Log(ctx, nil, "certificate_status_changed", "certificate", &certID, map[string]any{
			"certificate_id":  cert.ID,
			"primary_domain":  cert.PrimaryDomain,
			"previous_status": previousStatus,
			"status":          cert.Status,
			"last_error":      cert.LastError,
		})
	})
	exposureReportStore := store.NewExposureReportStore(db)
	exposureScanner := scanner.NewScanner(serviceStore, exposureReportStore, logger)

	userCredentialStore := store.NewUserCredentialStore(db)
	webAuthnService := auth.NewWebAuthnService(userCredentialStore, userStore)
	webAuthnService.Configure("Portlyn", cfg.FrontendBaseURL)
	authService.SetPasskeyChecker(webAuthnService.HasCredentials)
	if redisClient != nil {
		webAuthnService.SetSessionStore(auth.NewRedisWebAuthnSessionStore(redisClient, "portlyn:webauthn:session:"))
	}

	var configCache proxy.ConfigCache = proxy.NewInMemoryConfigCache()
	var configBus proxy.ConfigBus = proxy.NewInMemoryConfigBus()
	if redisClient != nil {
		configCache = proxy.NewRedisConfigCache(redisClient, "portlyn:proxy:routes")
		configBus = proxy.NewRedisConfigBus(redisClient, "portlyn:proxy:route-changed")
	}

	geoipLookup := geoip.NewLookup()
	countryUploads := store.NewCountryDatabaseStore(db)
	countryDatabase := geoip.NewUpdater(geoipLookup, geoip.Options{
		Dir: filepath.Join(filepath.Dir(cfg.CertificateStorageDir), "geo"),
		Config: func(ctx context.Context) (geoip.Config, error) {
			settings, err := appSettingsStore.Get(ctx)
			if err != nil || !settings.CountryDatabaseEnabled {
				return geoip.Config{}, err
			}
			out := geoip.Config{Enabled: true, Path: strings.TrimSpace(settings.GeoIPDBPath), Uploads: map[geoip.Kind]string{}}
			hashes, err := countryUploads.Hashes(ctx)
			for kind, sum := range hashes {
				out.Uploads[geoip.Kind(kind)] = sum
			}
			return out, err
		},
		Upload: func(ctx context.Context, kind geoip.Kind) ([]byte, error) {
			return countryUploads.Load(ctx, string(kind))
		},
		Logger: logger,
	})
	// Before the first request, services with country rules are closed until then.
	if err := countryDatabase.Refresh(context.Background()); err != nil {
		logger.Warn("country database: reading the settings failed", "error", err)
	}
	crowdSecClient := security.NewCrowdSec()
	crowdSecClient.SetLogger(logger)
	crowdSecClient.SetVersion(cfg.AppVersion)
	if currentSettings, err := appSettingsStore.Get(context.Background()); err == nil {
		if currentSettings.CrowdSecEnabled {
			interval := time.Duration(currentSettings.CrowdSecPollIntervalSecs) * time.Second
			crowdSecClient.Configure(currentSettings.CrowdSecAPIURL, currentSettings.CrowdSecAPIKeyEncrypted, interval)
		}
	}

	tunnelManager := tunnel.NewManager(nodeStore, clientStore, appSettingsStore)
	tunnelManager.SetPeople(userStore)
	tunnelServer := tunnel.NewServer(tunnel.ServerOptions{})
	tunnelManager.AttachServer(tunnelServer)
	if err := tunnelManager.Sync(context.Background()); err != nil {
		logger.Warn("tunnel: start server", "error", err)
	}

	accessLog, trafficCounter, err := openRequestLog(cfg, db, appSettingsStore, logger)
	if err != nil {
		logger.Error("failed to open access log", "error", err)
		os.Exit(1)
	}

	namedNetworks := store.NewNamedNetworkStore(db)
	networkBook := networks.NewBook(namedNetworks, logger)
	if err := networkBook.Refresh(context.Background()); err != nil {
		logger.Warn("named networks: reading failed", "error", err)
	}
	lock, err := lockdown.New(context.Background(), store.NewLockdownStore(db), logger)
	if err != nil {
		logger.Error("failed to read the lockdown state", "error", err)
		os.Exit(1)
	}
	visitorLimits := limits.Checker{
		Places:           geoipLookup,
		Networks:         networkBook,
		Reputation:       crowdSecClient,
		GeoIPFailOpen:    cfg.GeoIPFailOpen,
		CrowdSecFailOpen: cfg.CrowdSecFailOpen,
		Logger:           logger,
	}
	proxyManager := proxy.NewManager(
		routingStore,
		configCache,
		configBus,
		authService,
		auditLogger,
		logger,
		metrics,
		proxy.ManagerOptions{
			LocalCacheTTL:               cfg.RouteLocalCacheTTL,
			LocalCacheCapacity:          cfg.RouteLocalCacheSize,
			AdminHost:                   hostnameFromURL(cfg.FrontendBaseURL),
			TrustedProxyCIDRs:           cfg.TrustedProxyCIDRs,
			BootstrapAdminEnabled:       cfg.BootstrapAdminEnabled,
			BootstrapAdminAllowRemote:   cfg.BootstrapAdminAllowRemote,
			AdminAPITargetURL:           ownAPIURL(cfg.HTTPAddr),
			EmbeddedAdminUI:             embeddedFrontendHandler(),
			EmbeddedAdminUIScriptHashes: embeddedScriptHashes(),
			TunnelDialer:                tunnelServer,
			Limits:                      visitorLimits,
			Lockdown:                    lock,
			Changes:                     store.NewChangeStore(db),
			ContainerGateway:            portforward.ContainerGateway(),
			ServiceDeploymentStore:      serviceStore,
			BlockPrivateUpstreams:       !cfg.AllowPrivateUpstreams,
			ClientCertHeaderSecret:      cfg.SessionBridgeSecret,
			AccessLog:                   accessLog,
		},
	)

	clientCerts := store.NewClientCertificateStore(db, cfg.DataEncryptionSecrets())
	if _, err := clientCerts.ReencryptKeys(context.Background()); err != nil {
		logger.Error("failed to migrate the keys of client certificate authorities", "error", err)
		os.Exit(1)
	}
	certChecker := &clientcert.Checker{Certificates: clientCerts, Users: userStore, Groups: groupStore, Logger: logger}
	proxyManager.SetClientCertificates(certChecker)
	acmeManager.SetClientCertificates(proxyManager.AsksForClientCert, certChecker.Pool)

	healthChecks := []apihttp.HealthCheck{
		apihttp.NewDBHealthCheck(func(ctx context.Context) error {
			sqlDB, err := db.DB()
			if err != nil {
				return err
			}
			return sqlDB.PingContext(ctx)
		}),
	}
	if redisClient != nil {
		healthChecks = append(healthChecks, apihttp.NewNamedHealthCheck("redis", func(ctx context.Context) error {
			return redisClient.Ping(ctx).Err()
		}))
	}

	server := apihttp.NewServer(
		cfg,
		logger,
		db,
		authService,
		auditLogger,
		acmeManager,
		proxyManager,
		userStore,
		groupStore,
		nodeStore,
		clientStore,
		domainStore,
		certificateStore,
		dnsProviderStore,
		serviceGroupStore,
		serviceStore,
		appSettingsStore,
		loginTokenStore,
		auditStore,
		sessionStore,
		nodeEnrollmentTokenStore,
		auditWebhookStore,
		exposureReportStore,
		exposureScanner,
		tunnelManager,
		webAuthnService,
		metrics,
		bootWarnings,
		healthChecks...,
	)
	server.SetAccessLog(accessLog)
	server.ApplyDashboardAddress(context.Background())

	if migrated, err := server.MigrateDNSProviderSecrets(context.Background()); err != nil {
		logger.Error("failed to migrate dns provider secrets", "error", err)
		os.Exit(1)
	} else if migrated > 0 {
		logger.Info("migrated dns provider secrets to latest encryption", "updated", migrated)
	}

	if err := server.SyncProxyState(context.Background()); err != nil {
		logger.Error("failed to sync proxy state", "error", err)
		os.Exit(1)
	}

	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	server.SetNetworkSecurity(rootCtx, crowdSecClient)
	server.SetCountryDatabase(geoipLookup, countryDatabase)
	server.SetAccessControl(networkBook, lock)
	countryDatabase.Start(rootCtx)
	server.SetWebhookDispatcher(webhookDispatcher)
	server.FollowDashboardAddress(rootCtx)
	if redisClient != nil {
		server.SetNodeRateLimiter(rate.NewRedisLimiter(redisClient, "portlyn:node:ratelimit"))
	}
	authService.StartCacheJanitor(rootCtx)
	authService.StartVisitCleanup(rootCtx)
	forwarderReports := store.NewForwarderReportStore(db)
	proxyManager.SetForwarderReportHook(func(ctx context.Context, report domain.ForwarderReport) {
		if err := forwarderReports.Save(ctx, report); err != nil && ctx.Err() == nil {
			logger.Warn("saving forwarder report failed", "error", err)
		}
	})
	exposureScanner.SetForwarderReport(proxyManager.ForwarderReport)
	portForwards := portforward.New(portforward.Options{
		List: func(ctx context.Context) ([]domain.PortForward, error) {
			items, err := store.NewPortForwardStore(db).List(ctx)
			return lock.OpenPorts(items), err
		},
		Grants:     store.NewJoinStore(db).Grants,
		Gateway:    portforward.ContainerGateway(),
		DialTunnel: tunnelServer.DialContext,
		DialLocal:  portforward.LocalDialer(!cfg.AllowPrivateUpstreams, apihttp.OwnTCPPorts(cfg)),
		Limits:     visitorLimits,
		Logger:     logger,
	})
	server.SetPortForwards(portForwards)
	portForwards.Start(rootCtx)
	lock.OnChange(func(ctx context.Context) {
		if err := portForwards.Sync(ctx); err != nil {
			logger.Warn("port forwards: sync failed", "error", err)
		}
	})
	proxyManager.OnChange(func(ctx context.Context) {
		if err := errors.Join(networkBook.Refresh(ctx), portForwards.Sync(ctx), tunnelManager.ApplyPeers(ctx)); err != nil && ctx.Err() == nil {
			logger.Warn("following a change failed", "error", err)
		}
	})
	lock.Start(rootCtx)
	networkBook.Start(rootCtx)
	networks.Watch(rootCtx, tunnelServer, nodeStore, namedNetworks, logger)
	terminals := webterm.New(webterm.Options{Store: store.NewTerminalStore(db), Audit: auditLogger, Logger: logger, Dial: proxyManager.TerminalDialer(!cfg.AllowPrivateUpstreams)})
	terminals.Start(rootCtx)
	proxyManager.SetTerminals(terminals)
	trafficCounter.Start(rootCtx, portForwards.Totals)
	proxyManager.Start(rootCtx)
	go server.RunNodeSync(rootCtx)
	updateChecker := updatecheck.New(updatecheck.Options{
		Repo:           updateRepo,
		CurrentVersion: cfg.AppVersion,
		Interval:       cfg.UpdateCheckInterval,
		FirstDelay:     time.Minute,
		Logger:         logger,
		Enabled: func(ctx context.Context) bool {
			if !cfg.UpdateCheck {
				return false
			}
			settings, err := appSettingsStore.Get(ctx)
			return err != nil || !settings.UpdateCheckDisabled
		},
	})
	server.SetUpdateChecker(updateChecker)
	backups := backup.NewKeeper(backup.KeeperOptions{
		DB:         db,
		Dir:        cfg.BackupDir,
		Keep:       cfg.BackupKeep,
		Passphrase: cfg.BackupPassword(),
		Version:    cfg.AppVersion,
		Secrets:    cfg.Secrets(),
		Logger:     logger,
	})
	server.SetBackups(backups)
	backups.Start(rootCtx)
	updateChecker.Start(rootCtx)
	if crowdSecClient.Enabled() {
		crowdSecClient.Start(rootCtx)
	}
	exposureScanner.Start(rootCtx)
	server.FollowSetupFile(rootCtx, cfg.SetupFile)
	server.StartMonitoring(rootCtx, store.NewMonitorStore(db))
	server.StartContainers(rootCtx)

	apiServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           server.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	proxyHTTPHandler := acmeManager.ChallengeHandler(acmeManager.RedirectHandler(server.ProxyHandler()))

	openRequests := requestsUntil(rootCtx, lastRequests)
	proxyServer := &http.Server{
		BaseContext:       openRequests,
		Addr:              cfg.ProxyHTTPAddr,
		Handler:           proxyHTTPHandler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}

	var proxyHTTPSServer *http.Server
	var proxyTLSListener net.Listener

	go func() {
		logger.Info("starting api server", "addr", cfg.HTTPAddr, "version", cfg.AppVersion)
		if err := apiServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("api server stopped unexpectedly", "error", err)
			os.Exit(1)
		}
	}()

	go func() {
		logger.Info("starting proxy server", "addr", cfg.ProxyHTTPAddr, "version", cfg.AppVersion)
		if err := proxyServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("proxy server stopped unexpectedly", "error", err)
			os.Exit(1)
		}
	}()

	var httpsListener net.Listener
	if cfg.ProxyHTTPSAddr != "" {
		listener, err := net.Listen("tcp", cfg.ProxyHTTPSAddr)
		switch {
		case err == nil:
			httpsListener = listener
		case cfg.ACMERequired || acmeManager.HasStaticCertificate():
			logger.Error("failed to listen on https proxy addr", "error", err)
			os.Exit(1)
		default:
			logger.Warn("https proxy listener not started, certificates are not requested", "addr", cfg.ProxyHTTPSAddr, "error", err)
			acmeManager.Suspend()
		}
		if httpsListener != nil {
			acmeManager.SetServing()
			if !acmeManager.Active() && !acmeManager.HasStaticCertificate() {
				logger.Info("acme is disabled; https serves stored or self-signed certificates", "addr", cfg.ProxyHTTPSAddr)
			}
		}
	}

	if httpsListener != nil {
		proxyTLSListener = tls.NewListener(httpsListener, acmeManager.TLSConfig())
		proxyHTTPSServer = &http.Server{
			BaseContext:       openRequests,
			Addr:              cfg.ProxyHTTPSAddr,
			Handler:           acmeManager.ChallengeHandler(server.ProxyHandler()),
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
			MaxHeaderBytes:    64 << 10,
		}

		go func() {
			logger.Info("starting https proxy server", "addr", cfg.ProxyHTTPSAddr, "version", cfg.AppVersion)
			if err := proxyHTTPSServer.Serve(proxyTLSListener); err != nil && err != http.ErrServerClosed {
				logger.Error("https proxy server stopped unexpectedly", "error", err)
				os.Exit(1)
			}
		}()
	}

	if err := (deviceServices{
		cfg: cfg, manager: tunnelManager, server: tunnelServer, acme: acmeManager, settings: appSettingsStore,
		routes: routingStore, proxy: server.ProxyHandler(), https: httpsListener != nil, logger: logger,
	}).start(); err != nil {
		logger.Warn("tunnel: serve devices", "error", err)
	}

	acmeManager.Start(rootCtx, cfg.ACMELeader)
	go func() {
		if cfg.ACMELeader {
			server.CheckNewDNSProviders(rootCtx)
		}
		if err := acmeManager.EnsureAll(rootCtx); err != nil && rootCtx.Err() == nil {
			logger.Warn("requesting missing certificates failed", "error", err)
		}
	}()
	if cfg.AuditRetentionDays > 0 {
		go runAuditRetention(rootCtx, auditStore, cfg.AuditRetentionDays, logger)
	}
	<-rootCtx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	acmeManager.Stop()
	terminals.Shutdown()
	server.StopContainers(shutdownCtx)
	auditSink.Close()
	saveTraffic(trafficCounter, logger)
	if redisClient != nil {
		_ = redisClient.Close()
	}

	// Closing the database brings everything into the one file that people copy.
	closeStorage := func() {
		accessLog.Close()
		saveTraffic(trafficCounter, logger)
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	if err := apiServer.Shutdown(shutdownCtx); err != nil {
		closeStorage()
		logger.Error("api shutdown failed", "error", err)
		os.Exit(1)
	}
	if err := proxyServer.Shutdown(shutdownCtx); err != nil {
		closeStorage()
		logger.Error("proxy shutdown failed", "error", err)
		os.Exit(1)
	}
	if proxyHTTPSServer != nil {
		if err := proxyHTTPSServer.Shutdown(shutdownCtx); err != nil {
			closeStorage()
			logger.Error("https proxy shutdown failed", "error", err)
			os.Exit(1)
		}
	}
	closeStorage()
}

func printStartProblem(w io.Writer, cfg config.Config, err error) {
	// Without an address nothing was read yet, a check would name every setting.
	if cfg.HTTPAddr == "" {
		fmt.Fprintln(w, "Portlyn cannot start:", err)
		return
	}
	fmt.Fprintln(w, "Portlyn cannot start: the configuration has errors.")
	fmt.Fprintln(w, "")
	printValidationIssues(w, cfg.ValidationIssues(), false)
	fmt.Fprintln(w, "Run './portlyn doctor' to re-check, or './portlyn init' to generate a valid .env.")
}

func printUsage() {
	printUsageTo(os.Stdout)
}

func printUsageTo(w io.Writer) {
	fmt.Fprintln(w, `portlyn `+version+`

Usage:
  portlyn               start the server
  portlyn init          setup wizard (generates .env and admin user; --non-interactive for CI)
  portlyn doctor        validate the full environment and list every issue with a fix hint
  portlyn config check  alias for 'portlyn doctor'
  portlyn settings sync apply env values for env-controlled settings to the database
  portlyn token create  create an API token from the CLI (flags: --name, --role, --expires-days)
  portlyn lockdown on   let in only people with an account and close raw ports ('off' ends it, 'status' shows it)
  portlyn audit compact prune high-volume access rows and re-chain security events (flags: --yes, --no-vacuum)
  portlyn backup [file] write everything into one encrypted file
  portlyn restore <file> bring a backup back, also on another machine or database
  portlyn rescue        print a one-time link that lets a locked out admin back in (flag: --email)
  portlyn export        write the setup as a file without secrets (flags: --output, --url, --token)
  portlyn apply <file>  make the hub match a file or folder (flags: --dry-run, --prune, --url, --token)
  portlyn import <from> <file> turn a Pangolin blueprint ('pangolin') or a Nginx Proxy Manager database ('npm') into a setup file
  portlyn migrate       apply pending schema migrations ('status' to list, 'down <id>' to roll one back)
  portlyn update        download, verify and install the latest release (flags: --check, --version, --no-restart, --unit)
  portlyn verify-release verify a release signature in-process (--checksums, --bundle, --asset, --asset-name, --tag)
  portlyn version       print version and exit
  portlyn help          show this help

Documentation: https://github.com/portlyn/Portlyn`)
}

func hostnameFromURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if parsed, err := url.Parse(trimmed); err == nil {
		if host := parsed.Hostname(); host != "" {
			return host
		}
	}
	return ""
}

// ownAPIURL turns the listen address into one that this process can call.
func ownAPIURL(listen string) string {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil {
		return "http://127.0.0.1:8080"
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
