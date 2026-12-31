package main

import (
	"context"
	"crypto/tls"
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

	"portlyn/internal/accesslog"
	"portlyn/internal/acme"
	"portlyn/internal/audit"
	"portlyn/internal/auth"
	"portlyn/internal/backup"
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
		fmt.Fprintln(os.Stderr, "Portlyn cannot start: the configuration has errors.")
		fmt.Fprintln(os.Stderr, "")
		printValidationIssues(os.Stderr, cfg.ValidationIssues(), false)
		fmt.Fprintln(os.Stderr, "Run './portlyn doctor' to re-check, or './portlyn init' to generate a valid .env.")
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
	if result, err := auditStore.VerifyChain(context.Background()); err != nil {
		logger.Error("audit log integrity verification failed", "error", err)
	} else {
		logger.Info("audit log integrity verified", "entries", result.Verified, "latest_id", result.LatestID)
	}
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
	bootstrapAdminCertificate(context.Background(), cfg, domainStore, certificateStore, dnsProviderStore, logger)
	ensureServiceCertificates(context.Background(), cfg, serviceStore, certificateStore, dnsProviderStore, logger)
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
	tunnelServer := tunnel.NewServer(tunnel.ServerOptions{MTU: 1420})
	tunnelManager.AttachServer(tunnelServer)
	if startSettings, err := appSettingsStore.Get(context.Background()); err == nil && startSettings.TunnelEnabled {
		if _, ensureErr := tunnelManager.EnsureServerKey(context.Background()); ensureErr != nil {
			logger.Warn("tunnel: ensure server key", "error", ensureErr)
		} else if refreshed, refreshErr := appSettingsStore.Get(context.Background()); refreshErr != nil {
			logger.Warn("tunnel: reload settings", "error", refreshErr)
		} else if startErr := tunnelServer.Start(context.Background(), refreshed); startErr != nil {
			logger.Warn("tunnel: start server", "error", startErr)
		} else if err := tunnelManager.ApplyPeers(context.Background()); err != nil {
			logger.Warn("tunnel: apply peers", "error", err)
		}
	}

	accessLog, err := accesslog.New(accesslog.Options{
		Capacity:     cfg.AccessLogBuffer,
		FilePath:     cfg.AccessLogPath,
		MaxFileBytes: int64(cfg.AccessLogMaxSizeMB) << 20,
		MaxFiles:     cfg.AccessLogMaxFiles,
		Logger:       logger,
	})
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
			ServiceDeploymentStore:      serviceStore,
			BlockPrivateUpstreams:       !cfg.AllowPrivateUpstreams,
			ClientCertHeaderSecret:      cfg.SessionBridgeSecret,
			AccessLog:                   accessLog,
		},
	)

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
	if redisClient != nil {
		server.SetNodeRateLimiter(rate.NewRedisLimiter(redisClient, "portlyn:node:ratelimit"))
	}
	authService.StartCacheJanitor(rootCtx)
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
	lock.Start(rootCtx)
	networkBook.Start(rootCtx)
	networks.Watch(rootCtx, tunnelServer, nodeStore, namedNetworks, logger)
	proxyManager.Start(rootCtx)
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
	server.StartMonitoring(rootCtx, store.NewMonitorStore(db))

	apiServer := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           server.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	proxyHTTPHandler := acmeManager.HTTPChallengeHandler(server.ProxyHandler())
	if cfg.RedirectHTTPToHTTPS && acmeManager.HasHTTPS() {
		proxyHTTPHandler = acmeManager.HTTPChallengeHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			targetHost := r.Host
			if host, _, err := net.SplitHostPort(r.Host); err == nil {
				targetHost = host
			}
			target := "https://" + targetHost
			if httpsPort := portFromAddr(cfg.ProxyHTTPSAddr); httpsPort != "" && httpsPort != "443" {
				target += ":" + httpsPort
			}
			target += r.URL.RequestURI()
			http.Redirect(w, r, target, http.StatusMovedPermanently)
		}))
	}

	proxyServer := &http.Server{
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
		case acmeManager.HasHTTPS():
			logger.Error("failed to listen on https proxy addr", "error", err)
			os.Exit(1)
		default:
			logger.Warn("https proxy listener not started", "addr", cfg.ProxyHTTPSAddr, "error", err)
		}
		if httpsListener != nil && !acmeManager.HasHTTPS() {
			logger.Info("acme is disabled; https serves stored or self-signed certificates", "addr", cfg.ProxyHTTPSAddr)
		}
	}

	if httpsListener != nil {
		proxyTLSListener = tls.NewListener(httpsListener, acmeManager.TLSConfig())
		proxyHTTPSServer = &http.Server{
			Addr:              cfg.ProxyHTTPSAddr,
			Handler:           server.ProxyHandler(),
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

	if cfg.ACMELeader {
		acmeManager.StartWorker(rootCtx)
	}
	if cfg.AuditRetentionDays > 0 {
		go runAuditRetention(rootCtx, auditStore, cfg.AuditRetentionDays, logger)
	}
	<-rootCtx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	acmeManager.StopWorker()
	auditSink.Close()
	accessLog.Close()
	if redisClient != nil {
		_ = redisClient.Close()
	}

	if err := apiServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("api shutdown failed", "error", err)
		os.Exit(1)
	}
	if err := proxyServer.Shutdown(shutdownCtx); err != nil {
		logger.Error("proxy shutdown failed", "error", err)
		os.Exit(1)
	}
	if proxyHTTPSServer != nil {
		if err := proxyHTTPSServer.Shutdown(shutdownCtx); err != nil {
			logger.Error("https proxy shutdown failed", "error", err)
			os.Exit(1)
		}
	}
}

func portFromAddr(addr string) string {
	if addr == "" {
		return ""
	}
	if strings.HasPrefix(addr, ":") {
		return strings.TrimPrefix(addr, ":")
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return ""
	}
	return port
}

func printUsage() {
	printUsageTo(os.Stdout)
}

func printUsageTo(w io.Writer) {
	fmt.Fprintln(w, `portlyn `+version+`

Usage:
  portlyn               start the server (requires .env)
  portlyn init          setup wizard (generates .env and admin user; --non-interactive for CI)
  portlyn doctor        validate the full environment and list every issue with a fix hint
  portlyn config check  alias for 'portlyn doctor'
  portlyn settings sync apply env values for env-controlled settings to the database
  portlyn token create  create an API token from the CLI (flags: --name, --role, --expires-days)
  portlyn lockdown on   let in only people with an account and close raw ports ('off' ends it, 'status' shows it)
  portlyn audit compact prune high-volume access rows and re-chain security events (flags: --yes, --no-vacuum)
  portlyn backup [file] write everything into one encrypted file
  portlyn restore <file> bring a backup back, also on another machine or database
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
