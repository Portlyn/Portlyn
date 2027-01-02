// Package storetest gives tests a database without migrating it every time.
package storetest

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"portlyn/internal/config"
	"portlyn/internal/store"
)

var template = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "portlyn-template-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "portlyn.db")
	db, err := store.NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: path})
	if err != nil {
		return nil, err
	}
	if err := store.Migrate(context.Background(), db); err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	// The last connection writes everything into the one file.
	if err := sqlDB.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// Migrated puts an empty database with all migrations at path.
func Migrated(tb testing.TB, path string) {
	tb.Helper()
	content, err := template()
	if err == nil {
		err = os.WriteFile(path, content, 0o600)
	}
	if err != nil {
		tb.Fatalf("migrated database: %v", err)
	}
}
