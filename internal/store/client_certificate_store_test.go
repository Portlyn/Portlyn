package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestClientCertificateStore(t *testing.T) {
	checkClientCertificateStore(t, newMigrationTestDB(t))
}

func TestPostgresClientCertificateStore(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	checkClientCertificateStore(t, db)
}

func checkClientCertificateStore(t *testing.T, db *gorm.DB) {
	t.Helper()
	ctx, now := context.Background(), time.Now().UTC()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	oldKey, newKey := strings.Repeat("a", 32), strings.Repeat("b", 32)
	authority := &domain.ClientAuthority{Name: "Portlyn", CertificatePEM: "pem", ExpiresAt: now.Add(time.Hour)}
	if err := NewClientCertificateStore(db, []string{oldKey}).CreateAuthority(ctx, authority, "secret"); err != nil {
		t.Fatal(err)
	}
	if moved, err := NewClientCertificateStore(db, []string{newKey, oldKey}).ReencryptKeys(ctx); err != nil || moved != 1 {
		t.Fatalf("moved %d, %v", moved, err)
	}
	s := NewClientCertificateStore(db, []string{newKey})
	if items, err := s.Authorities(ctx); err != nil || len(items) != 1 {
		t.Fatalf("%v, %v", items, err)
	} else if key, err := s.AuthorityKey(items[0]); err != nil || key != "secret" {
		t.Fatalf("the key is lost: %q, %v", key, err)
	}

	add := func(name string) *domain.ClientCertificate {
		until := now.Add(time.Hour)
		item := &domain.ClientCertificate{Name: name, AuthorityID: authority.ID, Fingerprint: name, Identity: name, ExpiresAt: until, FileTokenHash: "token " + name, FileUntil: &until}
		if err := s.Create(ctx, item, "file"); err != nil {
			t.Fatal(err)
		}
		return item
	}
	phone, tablet := add("phone"), add("tablet")
	if err := s.Create(ctx, &domain.ClientCertificate{Name: "again", AuthorityID: authority.ID, Fingerprint: "phone", Identity: "phone", ExpiresAt: now}, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("the same certificate twice: %v", err)
	}
	if _, file, err := s.File(ctx, "token phone", now); err != nil || file != "file" {
		t.Fatalf("%q, %v", file, err)
	}
	if err := s.DropOldFiles(ctx, now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.File(ctx, "token phone", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an old file: %v", err)
	}
	if _, _, err := s.File(ctx, "", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("without a token: %v", err)
	}
	if err := s.Revoke(ctx, phone.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAuthority(ctx, authority.ID, now); err != nil {
		t.Fatal(err)
	}
	if item, err := s.GetByID(ctx, tablet.ID); err != nil || item.RevokedAt == nil {
		t.Fatalf("%+v, %v", item, err)
	}
}
