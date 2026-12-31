//go:build !windows

package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"portlyn/internal/config"
)

func TestANewDatabaseIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "portlyn.db")
	db, err := NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal"} {
		info, err := os.Stat(path + suffix)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", suffix, info, err)
		}
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
}
