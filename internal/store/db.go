package store

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"portlyn/internal/config"
)

func gormLogLevel(value string) gormlogger.LogLevel {
	switch value {
	case "silent", "off", "none":
		return gormlogger.Silent
	case "error":
		return gormlogger.Error
	case "info", "debug":
		return gormlogger.Info
	default:
		return gormlogger.Warn
	}
}

// SQLite forgets its pragmas with the connection, and the pool replaces its
// connection regularly. As part of the address they apply to every new one.
// A transaction that starts by reading cannot wait for the lock later on, it
// fails when another process, such as the command line, has written meanwhile.
func sqliteDSN(path string) string {
	pragmas := url.Values{"_txlock": {"immediate"}, "_pragma": {
		"busy_timeout(5000)",
		"journal_mode(WAL)",
		"synchronous(NORMAL)",
		"foreign_keys(1)",
		"temp_store(MEMORY)",
	}}.Encode()
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	return path + separator + pragmas
}

// createDatabaseFile makes a new database readable for the hub only. SQLite
// itself would let everybody on the machine read it.
func createDatabaseFile(path string) {
	if path == "" || strings.HasPrefix(path, "file:") || strings.Contains(path, ":memory:") {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		_ = file.Close()
	}
}

func NewDatabase(cfg config.Config) (*gorm.DB, error) {
	dbLogger := gormlogger.New(log.New(os.Stderr, "", log.LstdFlags), gormlogger.Config{
		SlowThreshold:             time.Second,
		LogLevel:                  gormLogLevel(cfg.DatabaseLogLevel),
		IgnoreRecordNotFoundError: true,
		// The values are hashes and sealed secrets as well.
		ParameterizedQueries: true,
	})
	// Without PrepareStmt: its cache takes a lock that a query waiting for a
	// connection keeps from the transaction holding it. With the single connection
	// of SQLite the whole hub then stands still.
	// PostgreSQL refuses a prepared SELECT * once a newer hub on the same
	// database has added a column.
	gormConfig := &gorm.Config{Logger: dbLogger, QueryFields: true}

	var (
		db  *gorm.DB
		err error
	)

	switch cfg.DatabaseDriver {
	case "postgres":
		// It refuses a prepared SELECT * once a newer hub on the same database
		// has added a column.
		gormConfig.QueryFields = true
		db, err = gorm.Open(postgres.Open(cfg.DatabaseURL), gormConfig)
	case "sqlite":
		createDatabaseFile(cfg.DatabasePath)
		db, err = gorm.Open(sqlite.Open(sqliteDSN(cfg.DatabasePath)), gormConfig)
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.DatabaseDriver)
	}
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	maxOpenConns := runtime.NumCPU() * 2
	if maxOpenConns < 4 {
		maxOpenConns = 4
	}
	if maxOpenConns > 16 {
		maxOpenConns = 16
	}
	maxIdleConns := maxOpenConns / 2
	if maxIdleConns < 2 {
		maxIdleConns = 2
	}

	if cfg.DatabaseDriver == "sqlite" {
		maxOpenConns = 1
		maxIdleConns = 1
	}

	sqlDB.SetMaxOpenConns(maxOpenConns)
	sqlDB.SetMaxIdleConns(maxIdleConns)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	return db, nil
}
