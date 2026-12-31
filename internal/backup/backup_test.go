package backup

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const passphrase = "correct horse battery"

func TestGuessingAPassphraseStaysSlow(t *testing.T) {
	if workFactor < 18 {
		t.Fatalf("work factor %d", workFactor)
	}
}

func openDatabase(t *testing.T, cfg config.Config) *gorm.DB {
	t.Helper()
	db, err := store.NewDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func sqliteDatabase(t *testing.T) *gorm.DB {
	return openDatabase(t, config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "portlyn.db")})
}

var auditKey = []byte("audit key")

// oldAuditEntry is signed as version 1.7 did it, with what PostgreSQL cannot keep.
func oldAuditEntry() *domain.AuditLog {
	entry := &domain.AuditLog{
		Timestamp: time.Date(2026, 12, 30, 1, 2, 3, 123456789, time.UTC), Action: "login", ResourceType: "auth",
		Path: "/a\x00b", UserAgent: strings.Repeat("u", 600), Details: `{"quote":"\"","line":"a\nb"}`,
	}
	signed, _ := json.Marshal(map[string]any{
		"prev_hash": "", "timestamp": entry.Timestamp.Format(time.RFC3339Nano), "request_id": "", "user_id": nil,
		"action": entry.Action, "resource_type": entry.ResourceType, "resource_id": nil, "method": "", "host": "",
		"path": entry.Path, "status_code": 0, "latency_ms": 0, "remote_addr": "", "user_agent": entry.UserAgent, "details": entry.Details,
	})
	mac := hmac.New(sha256.New, auditKey)
	mac.Write(signed)
	entry.Hash = hex.EncodeToString(mac.Sum(nil))
	return entry
}

func fill(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, item := range []any{
		&domain.User{Email: "lena@example.com", PasswordHash: "hash", Role: domain.RoleAdmin, Active: true},
		&domain.Domain{Name: "example.com", Type: "root", IPAllowlist: domain.JSONStringSlice{"10.0.0.0/8"}},
		&domain.DistributedKV{Bucket: "certmagic", Key: "k", Value: []byte{0, 255}, ModifiedAt: time.Date(2026, 12, 31, 1, 2, 3, 0, time.UTC)},
		oldAuditEntry(),
	} {
		if err := db.Create(item).Error; err != nil {
			t.Fatal(err)
		}
	}
}

func write(t *testing.T, db *gorm.DB) []byte {
	t.Helper()
	var file bytes.Buffer
	if err := Write(context.Background(), &file, db, passphrase, "v1.8.0", map[string]string{"JWT_SECRET": "top secret"}); err != nil {
		t.Fatal(err)
	}
	return file.Bytes()
}

func restore(t *testing.T, file []byte, db *gorm.DB) *Reader {
	t.Helper()
	reader, err := Open(bytes.NewReader(file), passphrase)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Restore(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return reader
}

func check(t *testing.T, db *gorm.DB) {
	t.Helper()
	var user domain.User
	var site domain.Domain
	var kv domain.DistributedKV
	var entry domain.AuditLog
	for _, item := range []any{&user, &site, &kv, &entry} {
		if err := db.First(item).Error; err != nil {
			t.Fatal(err)
		}
	}
	if user.Email != "lena@example.com" || !user.Active || len(site.IPAllowlist) != 1 || !bytes.Equal(kv.Value, []byte{0, 255}) ||
		kv.ModifiedAt.Unix() != 1798678923 || entry.Details != `{"quote":"\"","line":"a\nb"}` {
		t.Fatalf("%+v %+v %+v %+v", user, site, kv, entry)
	}
}

func TestBackupAndRestore(t *testing.T) {
	source := sqliteDatabase(t)
	fill(t, source)
	file := write(t, source)
	if bytes.Contains(file, []byte("example.com")) || bytes.Contains(file, []byte("top secret")) {
		t.Fatal("the file can be read without the passphrase")
	}
	target := sqliteDatabase(t)
	reader := restore(t, file, target)
	check(t, target)
	if reader.Manifest.Secrets["JWT_SECRET"] != "top secret" || reader.Manifest.Version != "v1.8.0" {
		t.Fatalf("%+v", reader.Manifest)
	}
}

func TestBrokenFilesAreRefused(t *testing.T) {
	source := sqliteDatabase(t)
	fill(t, source)
	file := write(t, source)

	if _, err := Open(bytes.NewReader(file), "another passphrase"); !errors.Is(err, ErrPassphrase) {
		t.Errorf("wrong passphrase: %v", err)
	}
	if _, err := Open(strings.NewReader("SQLite format 3"), passphrase); !errors.Is(err, ErrNoBackup) {
		t.Errorf("another file: %v", err)
	}
	target := sqliteDatabase(t)
	fill(t, target)
	for name, cut := range map[string][]byte{"cut off": file[:len(file)-40], "changed": append(append([]byte{}, file[:len(file)-30]...), make([]byte, 30)...)} {
		reader, err := Open(bytes.NewReader(cut), passphrase)
		if err == nil {
			_, err = reader.Restore(context.Background(), target)
		}
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	check(t, target)
	if err := Write(context.Background(), &bytes.Buffer{}, source, "short", "", nil); !errors.Is(err, ErrTooShort) {
		t.Errorf("short passphrase: %v", err)
	}
}

func TestMovingBetweenPostgresAndSQLite(t *testing.T) {
	dsn := os.Getenv("PORTLYN_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("PORTLYN_TEST_POSTGRES_URL is not set")
	}
	source := sqliteDatabase(t)
	fill(t, source)
	postgres := openDatabase(t, config.Config{DatabaseDriver: "postgres", DatabaseURL: dsn})
	restore(t, write(t, source), postgres)
	check(t, postgres)
	if err := postgres.Create(&domain.User{Email: "new@example.com", PasswordHash: "x", Role: domain.RoleViewer}).Error; err != nil {
		t.Fatalf("numbering after the restore: %v", err)
	}
	back := sqliteDatabase(t)
	restore(t, write(t, postgres), back)
	check(t, back)
	for name, db := range map[string]*gorm.DB{"SQLite": source, "PostgreSQL": postgres, "SQLite again": back} {
		if result, err := store.NewAuditStore(db, auditKey).VerifyChain(context.Background()); err != nil || result.Verified != 1 {
			t.Errorf("audit log on %s: %+v %v", name, result, err)
		}
	}
}
