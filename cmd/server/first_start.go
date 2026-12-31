package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/proxy"
	"portlyn/internal/setup"
	"portlyn/internal/store"
)

// firstStart waits for the first account when the hub has none. It returns the
// settings to start with.
func firstStart(cfg config.Config, db *gorm.DB, logger *slog.Logger) config.Config {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	needed, err := setup.Needed(ctx, cfg, db)
	if err != nil {
		logger.Error("failed to look for accounts", "error", err)
		os.Exit(1)
	}
	if !needed {
		return cfg
	}
	server, code := setup.New(setup.Options{Config: cfg, DB: db, Pages: dashboardPages(), Logger: logger})
	setup.PrintLink(os.Stdout, cfg.ProxyHTTPAddr, code)
	cfg, err = server.Run(ctx)
	if errors.Is(err, context.Canceled) {
		os.Exit(0)
	}
	if err != nil {
		logger.Error("the setup page could not be served", "error", err)
		os.Exit(1)
	}
	logger.Info("the hub is set up")
	return cfg
}

func dashboardPages() http.Handler {
	pages := embeddedFrontendHandler()
	if pages == nil {
		return nil
	}
	return proxy.StaticPages(pages, embeddedScriptHashes())
}

// useStoredAddress takes the address of the dashboard from the settings unless
// FRONTEND_BASE_URL fixes it.
func useStoredAddress(ctx context.Context, cfg *config.Config, settings *store.AppSettingsStore) {
	if !cfg.FrontendBaseURLDefault || cfg.AllowInsecureDevMode {
		return
	}
	if stored, err := settings.Get(ctx); err == nil && hostnameFromURL(stored.FrontendBaseURL) != "" {
		cfg.FrontendBaseURL = strings.TrimRight(strings.TrimSpace(stored.FrontendBaseURL), "/")
	}
}
