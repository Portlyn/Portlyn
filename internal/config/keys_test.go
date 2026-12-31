package config

import (
	"os"
	"path/filepath"
	"testing"
)

func emptyHub(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range append(KeyNames(), "DATABASE_URL", "DATABASE_DRIVER", "CERTIFICATE_STORAGE_DIR", "ALLOW_INSECURE_DEV_MODE", "DATA_ENCRYPTION_LEGACY_SECRETS") {
		t.Setenv(name, "")
	}
	t.Setenv("DATABASE_PATH", filepath.Join(dir, "data", "portlyn.db"))
	return dir
}

func forgetKeys(t *testing.T) {
	t.Helper()
	for _, name := range KeyNames() {
		t.Setenv(name, "")
	}
}

func TestAHubMakesItsOwnKeys(t *testing.T) {
	dir := emptyHub(t)
	if _, err := Load(); err == nil {
		t.Fatal("a command must not make keys")
	}
	first, err := LoadForStart()
	if err != nil || !first.KeysMade {
		t.Fatalf("%v %v", first.KeysMade, err)
	}
	info, err := os.Stat(filepath.Join(dir, "data", "keys.env"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	forgetKeys(t)
	second, err := Load()
	if err != nil || second.KeysMade || second.DataEncryptionSecret == "" || second.DataEncryptionSecret != first.DataEncryptionSecret {
		t.Fatalf("the keys changed: %v", err)
	}
}

func TestKeysAreNotReplaced(t *testing.T) {
	t.Run("one is set", func(t *testing.T) {
		emptyHub(t)
		t.Setenv("JWT_SECRET", "a-key-that-somebody-set-by-hand-1234567890")
		if _, err := LoadForStart(); err == nil {
			t.Fatal("started with half of the keys")
		}
	})
	t.Run("there is data", func(t *testing.T) {
		dir := emptyHub(t)
		if err := os.MkdirAll(filepath.Join(dir, "data"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "data", "portlyn.db"), []byte("SQLite format 3"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadForStart(); err == nil {
			t.Fatal("started with new keys for old data")
		}
	})
}
