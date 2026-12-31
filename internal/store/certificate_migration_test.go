package store

import (
	"context"
	"strings"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestUpgradeMarksImportedCertificates(t *testing.T) {
	checkCertificateUpgrade(t, newMigrationTestDB(t), "x'00'", "1")
}

func TestPostgresUpgradeMarksImportedCertificates(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	checkCertificateUpgrade(t, db, `'\x00'`, "true")
}

func checkCertificateUpgrade(t *testing.T, db *gorm.DB, blob, on string) {
	t.Helper()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := Rollback(ctx, db, "0011_certificates_by_themselves"); err != nil {
		t.Fatalf("go back to the schema of 1.7.1: %v", err)
	}
	for _, statement := range []string{
		`INSERT INTO domains (id, name, type) VALUES (1, 'example.com', 'root')`,
		`INSERT INTO certificates (id, domain_id, primary_domain, type, status, is_auto_renew, expires_at) VALUES
			(1, 1, 'Own.example.com', 'single', 'issued', ON, '2027-02-01 00:00:00'),
			(2, 1, 'example.com', 'single', 'issued', ON, '2027-02-01 00:00:00')`,
		`INSERT INTO stored_tls_certificates (domain, issuer_key, certificate, private_key, not_before, not_after) VALUES
			('own.example.com', 'manual_import', BLOB, BLOB, '2026-02-01 00:00:00', '2027-02-01 00:00:00'),
			('example.com', 'acme-v02.api.letsencrypt.org-directory', BLOB, BLOB, '2026-02-01 00:00:00', '2027-02-01 00:00:00')`,
	} {
		statement = strings.NewReplacer("BLOB", blob, "ON", on).Replace(statement)
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("upgrade: %v", err)
	}

	certificates, err := NewCertificateStore(db).List(ctx)
	if err != nil || len(certificates) != 2 {
		t.Fatalf("list: %d %v", len(certificates), err)
	}
	if own := certificates[0]; !own.Imported || own.IsAutoRenew {
		t.Errorf("the own certificate would still be renewed: %+v", own)
	}
	if issued := certificates[1]; issued.Imported || !issued.IsAutoRenew {
		t.Errorf("a certificate from Let's Encrypt was taken for an own one: %+v", issued)
	}
	if err := NewDomainStore(db).Update(ctx, &domain.Domain{ID: 1, Name: "example.com", Type: "root", IPAllowlist: domain.JSONStringSlice{}, IPBlocklist: domain.JSONStringSlice{}}); err != nil {
		t.Errorf("domains cannot be saved after the upgrade: %v", err)
	}
}
