package acme

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/dnscheck"
	"portlyn/internal/domain"
)

func TestOwnCertificateIsRead(t *testing.T) {
	certPEM, keyPEM := selfSignedPEM(t, []string{"*.Example.com", "example.com"}, time.Now().Add(400*24*time.Hour))
	otherPEM, otherKey := mustSelfSignedCertPEM(t, []string{"ca.example.net"})

	// Some authorities send the chain first.
	own, err := ReadOwnCertificate(string(otherPEM)+"\n"+string(certPEM), string(keyPEM))
	if err != nil || !slices.Equal(own.Names, []string{"*.example.com", "example.com"}) {
		t.Fatalf("got %v %v", own, err)
	}
	if !bytes.HasPrefix(own.certPEM, certPEM) {
		t.Error("the certificate of the server has to come first")
	}

	expiredPEM, expiredKey := selfSignedPEM(t, []string{"example.com"}, time.Now().Add(-time.Minute))
	for name, input := range map[string][2]string{
		"belong":   {string(certPEM), string(otherKey)},
		"BEGIN C":  {"hello", string(keyPEM)},
		"BEGIN P":  {string(certPEM), string(certPEM)},
		"expired":  {string(expiredPEM), string(expiredKey)},
		"password": {string(certPEM), "-----BEGIN ENCRYPTED PRIVATE KEY-----\nAAAA\n-----END ENCRYPTED PRIVATE KEY-----"},
	} {
		if _, err := ReadOwnCertificate(input[0], input[1]); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestOnlyHostNamesAreReadFromAFile(t *testing.T) {
	certPEM, keyPEM := mustSelfSignedCertPEM(t, []string{"<b>.example.com", "a..example.com", "10.0.0.1", "nas", "my_nas.example.com"})
	own, err := ReadOwnCertificate(string(certPEM), string(keyPEM))
	if err != nil || !slices.Equal(own.Names, []string{"my_nas.example.com"}) {
		t.Fatalf("got %v %v", own, err)
	}
}

func served(t *testing.T, hub *testHub, host string) *x509.Certificate {
	t.Helper()
	cert, err := hub.GetCertificate(&tls.ClientHelloInfo{ServerName: host})
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return leaf
}

func TestImportedCertificateStaysInPlace(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	certPEM, keyPEM := selfSignedPEM(t, []string{"example.com"}, time.Now().Add(20*24*time.Hour))
	own, err := ReadOwnCertificate(string(certPEM), string(keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	item := &domain.Certificate{DomainID: base.ID, RenewalWindowDays: 30}
	if err := hub.Import(ctx, item, own); err != nil {
		t.Fatal(err)
	}
	stored := hub.only(t)
	if !stored.Imported || stored.IsAutoRenew || stored.PrimaryDomain != "example.com" || !stored.ExpiresAt.Equal(own.Leaf.NotAfter) {
		t.Fatalf("got %+v", stored)
	}

	hub.outside.set("example.com", dnscheck.StateHere, true)
	hub.RequestDue(ctx)
	hub.Request(item.ID)
	hub.settle()
	if asked := hub.authority.names(); len(asked) != 0 {
		t.Fatalf("the authority was asked for %v", asked)
	}
	if hub.only(t).Status == domain.CertificateStatusFailed || !served(t, hub, "example.com").Equal(own.Leaf) {
		t.Fatal("the imported certificate was touched")
	}

	replacement, replacementKey := selfSignedPEM(t, []string{"www.example.com"}, time.Now().Add(300*24*time.Hour))
	if own, err = ReadOwnCertificate(string(replacement), string(replacementKey)); err != nil {
		t.Fatal(err)
	}
	if err := hub.Import(ctx, &stored, own); err != nil {
		t.Fatal(err)
	}
	if got := hub.only(t); got.PrimaryDomain != "www.example.com" || !served(t, hub, "www.example.com").Equal(own.Leaf) {
		t.Fatalf("got %+v", got)
	}
	if _, err := hub.tlsStore.LoadCertificate(ctx, "example.com"); err == nil {
		t.Error("the replaced certificate is still served for its old name")
	}
}

func TestRenewalLeavesTheNameOfAnImportedCertificate(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	certPEM, keyPEM := mustSelfSignedCertPEM(t, []string{"example.com"})
	own, err := ReadOwnCertificate(string(certPEM), string(keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	if err := hub.Import(ctx, &domain.Certificate{DomainID: base.ID, RenewalWindowDays: 30}, own); err != nil {
		t.Fatal(err)
	}
	// Nothing is in the storage of the authority, so a copy would fail.
	if err := hub.keepIssued(ctx, "authority", "Example.com"); err != nil {
		t.Fatalf("the name was overwritten: %v", err)
	}
	if err := hub.keepIssued(ctx, "authority", "other.example.com"); err == nil {
		t.Fatal("another name was skipped as well")
	}
}

func TestRemovingAnImportedCertificateBringsBackTheIssuedOne(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	hub.outside.set("example.com", dnscheck.StateHere, true)
	issued := &domain.Certificate{DomainID: base.ID, PrimaryDomain: "example.com", Type: "single", Status: "issued", ChallengeType: "http-01", IsAutoRenew: true}
	if err := hub.certificates.Create(ctx, issued); err != nil {
		t.Fatal(err)
	}
	certPEM, keyPEM := mustSelfSignedCertPEM(t, []string{"example.com"})
	own, err := ReadOwnCertificate(string(certPEM), string(keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	imported := &domain.Certificate{DomainID: base.ID, RenewalWindowDays: 30}
	if err := hub.Import(ctx, imported, own); err != nil {
		t.Fatal(err)
	}
	if err := hub.certificates.Delete(ctx, imported.ID); err != nil {
		t.Fatal(err)
	}
	if err := hub.Remove(ctx, imported); err != nil {
		t.Fatal(err)
	}
	hub.settle()
	if served(t, hub, "example.com").Equal(own.Leaf) || hub.only(t).Status != domain.CertificateStatusIssued {
		t.Fatal("the deleted certificate is still served")
	}
}

func importInto(t *testing.T, hub *testHub, item *domain.Certificate, names ...string) *OwnCertificate {
	t.Helper()
	certPEM, keyPEM := mustSelfSignedCertPEM(t, names)
	own, err := ReadOwnCertificate(string(certPEM), string(keyPEM))
	if err != nil {
		t.Fatal(err)
	}
	if err := hub.Import(context.Background(), item, own); err != nil {
		t.Fatal(err)
	}
	return own
}

func removeCertificate(t *testing.T, hub *testHub, item *domain.Certificate) {
	t.Helper()
	if err := hub.certificates.Delete(context.Background(), item.ID); err != nil {
		t.Fatal(err)
	}
	if err := hub.Remove(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	hub.settle()
}

func TestRemovingAnotherCertificateKeepsTheImportedFile(t *testing.T) {
	hub := newTestHub(t)
	base := hub.domain(t, "example.com")
	issued := &domain.Certificate{DomainID: base.ID, PrimaryDomain: "example.com", Type: "single", Status: "issued", ChallengeType: "http-01", IsAutoRenew: true}
	if err := hub.certificates.Create(context.Background(), issued); err != nil {
		t.Fatal(err)
	}
	old := &domain.Certificate{DomainID: base.ID, RenewalWindowDays: 30}
	importInto(t, hub, old, "example.com", "www.example.com")
	latest := importInto(t, hub, &domain.Certificate{DomainID: base.ID, RenewalWindowDays: 30}, "www.example.com", "example.com")

	for _, item := range []*domain.Certificate{issued, old} {
		removeCertificate(t, hub, item)
		for _, host := range []string{"example.com", "www.example.com"} {
			if !served(t, hub, host).Equal(latest.Leaf) {
				t.Fatalf("the imported certificate for %s is gone", host)
			}
		}
	}
}

func TestIssuedCertificateReturnsForNamesANewFileLacks(t *testing.T) {
	hub := newTestHub(t)
	base := hub.domain(t, "example.com")
	hub.outside.set("www.example.com", dnscheck.StateHere, true)
	issued := &domain.Certificate{DomainID: base.ID, PrimaryDomain: "www.example.com", Type: "single", Status: "issued", ChallengeType: "http-01", IsAutoRenew: true}
	if err := hub.certificates.Create(context.Background(), issued); err != nil {
		t.Fatal(err)
	}
	item := &domain.Certificate{DomainID: base.ID, RenewalWindowDays: 30}
	importInto(t, hub, item, "example.com", "www.example.com")
	importInto(t, hub, item, "example.com")
	hub.settle()
	if asked := hub.authority.names(); !slices.Equal(asked, []string{"www.example.com"}) {
		t.Fatalf("asked for %v", asked)
	}
}
