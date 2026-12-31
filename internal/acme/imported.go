package acme

import (
	"context"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"time"

	"portlyn/internal/domain"
)

// OwnCertificate is a certificate from a file with the key that belongs to it.
type OwnCertificate struct {
	Names   []string
	Leaf    *x509.Certificate
	certPEM []byte
	keyPEM  []byte
}

var hostPattern = regexp.MustCompile(`^(\*\.)?([a-z0-9_-]+\.)+[a-z0-9-]*[a-z][a-z0-9-]*$`)

// ReadOwnCertificate checks a certificate and its key and reads the names. The
// chain may come in any order.
func ReadOwnCertificate(certPEM, keyPEM string) (*OwnCertificate, error) {
	key, err := readKey(keyPEM)
	if err != nil {
		return nil, err
	}
	var chain []*x509.Certificate
	for rest := []byte(certPEM); ; {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		item, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, errors.New("the certificate cannot be read")
		}
		chain = append(chain, item)
	}
	if len(chain) == 0 {
		return nil, errors.New("there is no certificate in the file, it starts with -----BEGIN CERTIFICATE-----")
	}
	own := slices.IndexFunc(chain, func(item *x509.Certificate) bool {
		public, ok := key.Public().(interface{ Equal(crypto.PublicKey) bool })
		return ok && public.Equal(item.PublicKey)
	})
	if own < 0 {
		return nil, errors.New("the private key does not belong to this certificate")
	}
	leaf := chain[own]
	if time.Now().After(leaf.NotAfter) {
		return nil, fmt.Errorf("the certificate expired on %s", leaf.NotAfter.UTC().Format(time.DateOnly))
	}

	out := &OwnCertificate{Leaf: leaf}
	names := leaf.DNSNames
	if len(names) == 0 {
		names = []string{leaf.Subject.CommonName}
	}
	for _, name := range names {
		name = normalizeDomain(name)
		if hostPattern.MatchString(name) && !slices.Contains(out.Names, name) {
			out.Names = append(out.Names, name)
		}
	}
	if len(out.Names) == 0 {
		return nil, errors.New("the certificate contains no host name")
	}
	for _, item := range append([]*x509.Certificate{leaf}, slices.Delete(slices.Clone(chain), own, own+1)...) {
		out.certPEM = append(out.certPEM, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: item.Raw})...)
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, errors.New("the private key cannot be read")
	}
	out.keyPEM = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw})
	if _, err := tls.X509KeyPair(out.certPEM, out.keyPEM); err != nil {
		return nil, errors.New("the certificate and the private key cannot be used together")
	}
	return out, nil
}

func readKey(raw string) (crypto.Signer, error) {
	for rest := []byte(raw); ; {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			return nil, errors.New("there is no private key in the file, it starts with -----BEGIN PRIVATE KEY-----")
		}
		if !strings.HasSuffix(block.Type, "PRIVATE KEY") {
			continue
		}
		if block.Type == "ENCRYPTED PRIVATE KEY" || block.Headers["DEK-Info"] != "" {
			return nil, errors.New("the private key is protected by a password. Remove the password first")
		}
		if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
			if signer, ok := key.(crypto.Signer); ok {
				return signer, nil
			}
		}
		if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
			return key, nil
		}
		if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
			return key, nil
		}
		return nil, errors.New("the private key cannot be read")
	}
}

// Import puts an own certificate into place. From then on nothing renews it.
func (m *Manager) Import(ctx context.Context, item *domain.Certificate, own *OwnCertificate) error {
	replaced := []string{}
	if item.ID != 0 {
		replaced = certificateNames(item)
	}
	now := time.Now().UTC()
	issued := own.Leaf.NotBefore.UTC()
	item.PrimaryDomain = own.Names[0]
	item.SANs = nil
	item.Type = domain.CertificateTypeSingle
	for _, name := range own.Names[1:] {
		item.Type = domain.CertificateTypeMultiSAN
		item.SANs = append(item.SANs, domain.CertificateSAN{DomainName: name})
	}
	if slices.ContainsFunc(own.Names, domain.IsWildcardHost) {
		item.Type = domain.CertificateTypeWildcard
	}
	item.Imported, item.IsAutoRenew = true, false
	item.DNSProviderID, item.DNSProvider = nil, nil
	item.ChallengeType = domain.CertificateChallengeHTTP01
	item.Issuer = domain.CertificateIssuerLetsEncryptProd
	item.IssuedAt, item.LastCheckedAt = &issued, &now
	item.ExpiresAt = own.Leaf.NotAfter.UTC()
	item.NextRenewalAt, item.NextAttemptAt = nil, nil
	item.LastError, item.FailureCode, item.FailureCount, item.Step = "", "", 0, ""
	item.Status = m.statusOf(item.ExpiresAt, now)

	if item.ID == 0 {
		if err := m.certificates.Create(ctx, item); err != nil {
			return err
		}
	} else if err := m.certificates.Update(ctx, item); err != nil {
		return err
	}
	for _, name := range own.Names {
		if err := m.tlsStore.StorePEM(ctx, name, domain.ImportedIssuerKey, own.certPEM, own.keyPEM, nil); err != nil {
			return err
		}
	}
	return m.release(ctx, replaced)
}

// Remove deletes the files of a certificate that is gone. Others for the same
// names step in again.
func (m *Manager) Remove(ctx context.Context, item *domain.Certificate) error {
	names := certificateNames(item)
	if !item.Imported {
		for _, name := range names {
			if err := m.storage.DeleteCertificatesForDomain(ctx, normalizeDomain(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return m.release(ctx, names)
}

// release takes names out of service. An imported certificate keeps its names,
// nobody could bring its file back.
func (m *Manager) release(ctx context.Context, names []string) error {
	imported, err := m.certificates.ImportedNames(ctx)
	if err != nil {
		return err
	}
	free := map[string]bool{}
	for _, name := range names {
		if name = normalizeDomain(name); imported[name] {
			continue
		}
		if err := m.tlsStore.DeleteCertificate(ctx, name); err != nil {
			return err
		}
		free[name] = true
	}
	others, err := m.certificates.List(ctx)
	if err != nil {
		return err
	}
	for _, other := range others {
		if other.Imported || other.Status == domain.CertificateStatusFailed || !slices.ContainsFunc(certificateNames(&other), func(name string) bool {
			return free[normalizeDomain(name)]
		}) {
			continue
		}
		if err := m.certificates.SetStatus(ctx, other.ID, domain.CertificateStatusPending); err != nil {
			return err
		}
		m.Request(other.ID)
	}
	return nil
}
