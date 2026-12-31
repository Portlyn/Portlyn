package main

import (
	"context"
	"log/slog"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/accesslog"
	"portlyn/internal/config"
	apihttp "portlyn/internal/http"
	"portlyn/internal/store"
	"portlyn/internal/traffic"
)

func openRequestLog(cfg config.Config, db *gorm.DB, settings *store.AppSettingsStore, logger *slog.Logger) (*accesslog.Recorder, *traffic.Counter, error) {
	counter := traffic.NewCounter(traffic.Options{Store: store.NewTrafficStore(db), Key: []byte(cfg.DataEncryptionSecret), Logger: logger})
	recorder, err := accesslog.New(accesslog.Options{
		Dir:          cfg.RequestLogDir,
		Capacity:     cfg.AccessLogBuffer,
		FilePath:     cfg.AccessLogPath,
		MaxFileBytes: int64(cfg.AccessLogMaxSizeMB) << 20,
		MaxFiles:     cfg.AccessLogMaxFiles,
		Settings:     apihttp.RequestLogRules(settings),
		Observe:      counter.Request,
		Logger:       logger,
	})
	return recorder, counter, err
}

func saveTraffic(counter *traffic.Counter, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := counter.Save(ctx); err != nil {
		logger.Warn("traffic: saving failed", "error", err)
	}
}
