package clientcert

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"log/slog"
	"math/big"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"software.sslmate.com/src/go-pkcs12"

	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/store/storetest"
)

func newChecker(t *testing.T) *Checker {
	t.Helper()
	path := filepath.Join(t.TempDir(), "portlyn.db")
	storetest.Migrated(t, path)
	db, err := store.NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: path})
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
	return &Checker{
		Certificates: store.NewClientCertificateStore(db, []string{"12345678901234567890123456789012"}),
		Users:        store.NewUserStore(db),
		Groups:       store.NewGroupStore(db),
		Logger:       slog.New(slog.DiscardHandler),
	}
}

func issue(t *testing.T, authority domain.ClientAuthority, key, name string, until time.Time) (*domain.ClientCertificate, []*x509.Certificate) {
	t.Helper()
	password := NewPassword()
	item, file, err := Issue(authority, key, name, password, time.Now(), until)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := pkcs12.Decode(file, "wrong"); err == nil {
		t.Fatal("the file opens with any password")
	}
	private, leaf, err := pkcs12.Decode(file, password)
	if err != nil {
		t.Fatal(err)
	}
	if !private.(*ecdsa.PrivateKey).PublicKey.Equal(leaf.PublicKey) || leaf.Subject.CommonName != name {
		t.Fatalf("%v", leaf.Subject)
	}
	return item, []*x509.Certificate{leaf}
}

func TestCheckerKnowsItsOwnCertificates(t *testing.T) {
	c, ctx := newChecker(t), context.Background()
	authority, key, err := NewAuthority("Portlyn", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Certificates.CreateAuthority(ctx, authority, key); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(authority.KeyEncrypted, "PRIVATE") {
		t.Fatal("the key is stored as it is")
	}
	if stored, err := c.Certificates.AuthorityKey(*authority); err != nil || stored != key {
		t.Fatalf("the key does not come back: %v", err)
	}

	lost, lostChain := issue(t, *authority, key, "lost", time.Now().Add(time.Hour))
	if got := c.Check(ctx, lostChain).Reason; got != Unknown {
		t.Fatalf("a certificate that is not in the list: %q", got)
	}
	if err := c.Certificates.Create(ctx, lost, ""); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, lostChain); got.Reason != "" || got.Certificate.Name != "lost" {
		t.Fatalf("%+v", got)
	}
	if item, _ := c.Certificates.GetByID(ctx, lost.ID); item.LastUsedAt == nil {
		t.Fatal("the last use is not saved")
	}
	if err := c.Certificates.Revoke(ctx, lost.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, lostChain).Reason; got != Revoked {
		t.Fatalf("revoked: %q", got)
	}

	old, oldChain := issue(t, *authority, key, "old", time.Now().Add(-time.Minute))
	if err := c.Certificates.Create(ctx, old, ""); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, oldChain).Reason; got != Expired {
		t.Fatalf("expired: %q", got)
	}
	if got := c.Check(ctx, nil).Reason; got != Missing {
		t.Fatalf("missing: %q", got)
	}
}

func TestCertificateOfAPerson(t *testing.T) {
	c, ctx := newChecker(t), context.Background()
	authority, key, _ := NewAuthority("Portlyn", time.Now())
	if err := c.Certificates.CreateAuthority(ctx, authority, key); err != nil {
		t.Fatal(err)
	}
	user := &domain.User{Email: "lena@example.com", Role: domain.RoleViewer, Active: true}
	if err := c.Users.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	item, chain := issue(t, *authority, key, "phone", time.Now().Add(time.Hour))
	item.UserID = &user.ID
	if err := c.Certificates.Create(ctx, item, ""); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, chain); got.Reason != "" || got.User.Email != user.Email {
		t.Fatalf("%+v", got)
	}
	if err := c.Users.UpdateColumns(ctx, user.ID, map[string]any{"active": false}); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, chain); got.Reason != Inactive || got.User != nil {
		t.Fatalf("deactivated: %+v", got)
	}
}

func TestUploadedAuthority(t *testing.T) {
	c, ctx := newChecker(t), context.Background()
	made, key, _ := NewAuthority("Company", time.Now())
	_, otherKey, _ := NewAuthority("Other", time.Now())
	if _, err := ParseAuthority(made.CertificatePEM, otherKey, time.Now()); err == nil {
		t.Fatal("takes the key of another authority")
	}
	uploaded, err := ParseAuthority(made.CertificatePEM, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Certificates.CreateAuthority(ctx, uploaded, ""); err != nil {
		t.Fatal(err)
	}
	_, chain := issue(t, *made, key, "laptop", time.Now().Add(time.Hour))
	got := c.Check(ctx, chain)
	if got.Reason != "" || got.Certificate.Name != "laptop" || got.Certificate.AuthorityID != uploaded.ID {
		t.Fatalf("%+v", got)
	}
	if err := c.Certificates.Revoke(ctx, got.Certificate.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, chain).Reason; got != Revoked {
		t.Fatalf("revoked: %q", got)
	}

	_, second := issue(t, *made, key, "tablet", time.Now().Add(time.Hour))
	if got := c.Check(ctx, second).Reason; got != "" {
		t.Fatal(got)
	}
	if err := c.Certificates.DeleteAuthority(ctx, uploaded.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, second).Reason; got != Unknown {
		t.Fatalf("the authority is gone: %q", got)
	}
}

// Whoever holds a certificate can turn an ECDSA signature s into n-s. The result
// has other bytes and is still signed by the authority.
func resign(t *testing.T, cert *x509.Certificate) *x509.Certificate {
	t.Helper()
	var signature struct{ R, S *big.Int }
	if _, err := asn1.Unmarshal(cert.Signature, &signature); err != nil {
		t.Fatal(err)
	}
	signature.S.Sub(elliptic.P256().Params().N, signature.S)
	value, err := asn1.Marshal(signature)
	if err != nil {
		t.Fatal(err)
	}
	der, err := asn1.Marshal(struct {
		TBS       asn1.RawValue
		Algorithm pkix.AlgorithmIdentifier
		Signature asn1.BitString
	}{asn1.RawValue{FullBytes: cert.RawTBSCertificate}, pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}}, asn1.BitString{Bytes: value, BitLength: 8 * len(value)}})
	if err != nil {
		t.Fatal(err)
	}
	changed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

func TestChangedSignatureStaysRevoked(t *testing.T) {
	c, ctx := newChecker(t), context.Background()
	made, key, _ := NewAuthority("Company", time.Now())
	uploaded, err := ParseAuthority(made.CertificatePEM, key, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Certificates.CreateAuthority(ctx, uploaded, key); err != nil {
		t.Fatal(err)
	}
	item, chain := issue(t, *uploaded, key, "lost", time.Now().Add(time.Hour))
	if err := c.Certificates.Create(ctx, item, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.Certificates.Revoke(ctx, item.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := c.Check(ctx, []*x509.Certificate{resign(t, chain[0])}).Reason; got != Revoked {
		t.Fatalf("a revoked certificate with another signature: %q", got)
	}
}

func TestLongNameOfAnAuthority(t *testing.T) {
	made, _, err := NewAuthority(strings.Repeat("\u00fc", 300), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	uploaded, err := ParseAuthority(made.CertificatePEM, "", time.Now())
	if err != nil || len([]rune(uploaded.Name)) > 100 {
		t.Fatalf("%d letters, %v", len([]rune(uploaded.Name)), err)
	}
}
