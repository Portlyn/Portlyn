package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"portlyn/internal/domain"
)

// computeLegacyAuditHash signs like a hub that was built with the first JSON encoder.
func computeLegacyAuditHash(key []byte, prevHash string, item *domain.AuditLog) string {
	encoded, _ := json.Marshal(auditHashPayload(prevHash, item, legacyInvalidUTF8Marker))
	return signAuditPayload(key, []byte(strings.ReplaceAll(string(encoded), legacyInvalidUTF8Marker, legacyInvalidUTF8Escape)))
}

func invalidUTF8AuditLog() domain.AuditLog {
	return domain.AuditLog{
		Timestamp:    time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC),
		Action:       "proxy_access",
		ResourceType: "service",
		Method:       "GET",
		Host:         "app.example.com",
		Path:         "/a\xffb",
		StatusCode:   403,
		UserAgent:    "curl\xff\xfe",
	}
}

func TestAuditHashPayloadEncodesInvalidUTF8Explicitly(t *testing.T) {
	item := invalidUTF8AuditLog()

	current, _ := json.Marshal(auditHashPayload("", &item, string(utf8.RuneError)))
	if !strings.Contains(string(current), `"user_agent":"curl`+strings.Repeat(string(utf8.RuneError), 2)+`"`) {
		t.Fatalf("current payload: %s", current)
	}

	legacy, _ := json.Marshal(auditHashPayload("", &item, legacyInvalidUTF8Marker))
	legacy = []byte(strings.ReplaceAll(string(legacy), legacyInvalidUTF8Marker, legacyInvalidUTF8Escape))
	if !strings.Contains(string(legacy), `"user_agent":"curl`+strings.Repeat(legacyInvalidUTF8Escape, 2)+`"`) || !strings.Contains(string(legacy), `"path":"/a`+legacyInvalidUTF8Escape+`b"`) {
		t.Fatalf("legacy payload: %s", legacy)
	}
}

func TestVerifyAcceptsRowsHashedByEitherJSONEncoder(t *testing.T) {
	key := []byte("test-key")
	legacy := invalidUTF8AuditLog()
	legacy.ID = 1
	legacy.Hash = computeLegacyAuditHash(key, "", &legacy)

	current := invalidUTF8AuditLog()
	current.ID = 2
	current.PrevHash = legacy.Hash
	current.Hash = computeAuditHash(key, legacy.Hash, &current)

	if legacy.Hash == computeAuditHash(key, "", &legacy) {
		t.Fatal("expected legacy and current hashes to differ for invalid utf-8")
	}
	if err := VerifyAuditHashChain(key, []domain.AuditLog{legacy, current}); err != nil {
		t.Fatalf("verify: %v", err)
	}

	tampered := legacy
	tampered.UserAgent = "wget\xff\xfe"
	if err := VerifyAuditHashChain(key, []domain.AuditLog{tampered}); err == nil {
		t.Fatal("expected tampered row to fail verification")
	}
}

func TestVerifyAcceptsWhatPostgresKeptOfAnOldEntry(t *testing.T) {
	key := []byte("test-key")
	old := domain.AuditLog{ID: 1, Action: "login", Path: "/a\x00b", Timestamp: time.Date(2026, 10, 1, 12, 0, 0, 123456789, time.UTC)}
	old.Hash = computeAuditHash(key, "", &old)

	kept := old
	kept.Path = storableText(old.Path)
	kept.Timestamp = old.Timestamp.Truncate(time.Microsecond).In(time.FixedZone("", 7200))
	if err := VerifyAuditHashChain(key, []domain.AuditLog{kept}); err != nil {
		t.Fatal(err)
	}

	for name, change := range map[string]func(*domain.AuditLog){
		"time":        func(item *domain.AuditLog) { item.Timestamp = item.Timestamp.Add(time.Microsecond) },
		"nanoseconds": func(item *domain.AuditLog) { item.Timestamp = old.Timestamp.Add(1) },
		"path":        func(item *domain.AuditLog) { item.Path = "/ab" },
		"action":      func(item *domain.AuditLog) { item.Action = "logout" },
	} {
		changed := kept
		change(&changed)
		if err := VerifyAuditHashChain(key, []domain.AuditLog{changed}); err == nil {
			t.Errorf("a changed %s was accepted", name)
		}
	}
}

func TestAuditCreateStoresValidUTF8AndKeepsChainAfterLegacyRows(t *testing.T) {
	s := newAuditTestStore(t)
	ctx := context.Background()

	legacy := invalidUTF8AuditLog()
	legacy.Hash = computeLegacyAuditHash(s.hmacKey, "", &legacy)
	if err := s.db.WithContext(ctx).Create(&legacy).Error; err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	item := invalidUTF8AuditLog()
	if err := s.Create(ctx, &item); err != nil {
		t.Fatalf("create: %v", err)
	}
	var stored domain.AuditLog
	if err := s.db.WithContext(ctx).First(&stored, item.ID).Error; err != nil {
		t.Fatalf("load: %v", err)
	}
	if !utf8.ValidString(stored.UserAgent) || !utf8.ValidString(stored.Path) {
		t.Fatalf("stored invalid utf-8: %q %q", stored.UserAgent, stored.Path)
	}

	result, err := s.VerifyChain(ctx)
	if err != nil {
		t.Fatalf("verify chain: %v", err)
	}
	if result.Verified != 2 {
		t.Fatalf("expected 2 verified rows, got %d", result.Verified)
	}
}

func TestAuditTimeSurvivesPostgres(t *testing.T) {
	item := domain.AuditLog{Action: "setup_completed", Timestamp: time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)}
	sanitizeAuditLog(&item)
	if got := item.Timestamp.Nanosecond(); got != 123456000 {
		t.Fatalf("the time is hashed with %d ns", got)
	}
}

func TestAuditLogNamesAnotherKey(t *testing.T) {
	s := newAuditTestStore(t)
	ctx := context.Background()
	if _, err := s.VerifyChain(ctx); err != nil {
		t.Fatal(err)
	}
	other := NewAuditStore(s.db, []byte("another-key"))
	if _, err := other.VerifyChain(ctx); !errors.Is(err, ErrAuditKey) {
		t.Fatalf("before the first entry: %v", err)
	}
	if err := s.Create(ctx, &domain.AuditLog{Action: "login", Timestamp: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := other.VerifyChain(ctx); !errors.Is(err, ErrAuditKey) {
		t.Fatalf("with entries: %v", err)
	}
	if err := s.db.Model(&domain.AuditLog{}).Where("1 = 1").Update("action", "logout").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.VerifyChain(ctx); err == nil || errors.Is(err, ErrAuditKey) {
		t.Fatalf("a changed entry: %v", err)
	}
	if _, err := other.Compact(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := other.VerifyChain(ctx); err != nil {
		t.Fatalf("after signing again: %v", err)
	}
}

func BenchmarkVerifyEntryFromPostgres(b *testing.B) {
	key := []byte("test-key")
	item := domain.AuditLog{ID: 1, Action: "login", UserAgent: strings.Repeat("x", 120), Timestamp: time.Date(2026, 10, 1, 12, 0, 0, 123456500, time.UTC)}
	item.Hash = computeAuditHash(key, "", &item)
	item.Timestamp = item.Timestamp.Truncate(time.Microsecond)
	for b.Loop() {
		if err := VerifyAuditHashChain(key, []domain.AuditLog{item}); err != nil {
			b.Fatal(err)
		}
	}
}
