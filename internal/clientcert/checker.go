package clientcert

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const (
	Missing  = "client_cert_missing"
	Unknown  = "client_cert_unknown"
	Expired  = "client_cert_expired"
	Revoked  = "client_cert_revoked"
	Inactive = "client_cert_inactive_user"
)

const touchEvery = time.Minute

func Fingerprint(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.Raw)
	return hex.EncodeToString(sum[:])
}

// identity ignores the signature: whoever holds a certificate can change an ECDSA
// signature so that it stays valid, and would get around a revocation.
func identity(cert *x509.Certificate) string {
	sum := sha256.Sum256(cert.RawTBSCertificate)
	return hex.EncodeToString(sum[:])
}

type Checker struct {
	Certificates *store.ClientCertificateStore
	Users        *store.UserStore
	Groups       *store.GroupStore
	Logger       *slog.Logger
}

// Result tells who holds a certificate. Reason is empty when it is good.
type Result struct {
	Certificate *domain.ClientCertificate
	User        *domain.User
	GroupIDs    []uint
	Reason      string
}

// Check reads the database for every request, so that a revoked certificate stops
// at once on every hub and on connections that are open already.
func (c *Checker) Check(ctx context.Context, peer []*x509.Certificate) Result {
	if len(peer) == 0 {
		return Result{Reason: Missing}
	}
	item, err := c.Certificates.FindByIdentity(ctx, identity(peer[0]))
	if errors.Is(err, store.ErrNotFound) {
		item, err = c.remember(ctx, peer)
	}
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			c.Logger.Error("checking a client certificate failed", "error", err)
		}
		return Result{Reason: Unknown}
	}
	return c.CheckKnown(ctx, item, true)
}

// CheckKnown judges a certificate from the list.
func (c *Checker) CheckKnown(ctx context.Context, item *domain.ClientCertificate, used bool) Result {
	now := time.Now()
	result := Result{Certificate: item}
	switch {
	case item.RevokedAt != nil:
		result.Reason = Revoked
	case !now.Before(item.ExpiresAt):
		result.Reason = Expired
	case item.UserID != nil:
		user, err := c.Users.GetByID(ctx, *item.UserID)
		if err == nil && user.Active {
			result.User = user
			result.GroupIDs, err = c.Groups.ListGroupIDsForUser(ctx, user.ID)
		}
		if err != nil || !user.Active {
			result.Reason = Inactive
		}
	}
	if result.Reason == "" && used && (item.LastUsedAt == nil || now.Sub(*item.LastUsedAt) >= touchEvery) {
		if err := c.Certificates.Touch(ctx, item.ID, now); err != nil {
			c.Logger.Warn("saving the last use of a client certificate failed", "error", err)
		}
	}
	return result
}

// remember lists a certificate that an uploaded authority signed elsewhere, so
// that it can be revoked. Those of the hub's own authority are all in the list.
func (c *Checker) remember(ctx context.Context, peer []*x509.Certificate) (*domain.ClientCertificate, error) {
	authorities, err := c.Certificates.Authorities(ctx)
	if err != nil {
		return nil, err
	}
	intermediates := x509.NewCertPool()
	for _, cert := range peer[1:] {
		intermediates.AddCert(cert)
	}
	for _, authority := range authorities {
		if !authority.Uploaded {
			continue
		}
		roots := x509.NewCertPool()
		roots.AppendCertsFromPEM([]byte(authority.CertificatePEM))
		chains, err := peer[0].Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}})
		if err != nil {
			continue
		}
		until := peer[0].NotAfter
		for _, cert := range chains[0] {
			if cert.NotAfter.Before(until) {
				until = cert.NotAfter
			}
		}
		item := &domain.ClientCertificate{Name: nameOf(peer[0]), AuthorityID: authority.ID, Fingerprint: Fingerprint(peer[0]), Identity: identity(peer[0]), ExpiresAt: until.UTC()}
		if err := c.Certificates.Create(ctx, item, ""); err != nil && !errors.Is(err, store.ErrConflict) {
			return nil, err
		}
		return c.Certificates.FindByIdentity(ctx, item.Identity)
	}
	return nil, store.ErrNotFound
}

func nameOf(cert *x509.Certificate) string {
	name := shorten(cert.Subject.CommonName)
	if name == "" {
		name = "Certificate " + cert.SerialNumber.Text(16)
	}
	return name
}

// shorten makes a name from a certificate fit for the database.
func shorten(name string) string {
	name = strings.ReplaceAll(strings.ToValidUTF8(name, ""), "\x00", "")
	if letters := []rune(name); len(letters) > 100 {
		name = string(letters[:100])
	}
	return name
}

// Pool holds the authorities whose certificates a browser should offer.
func (c *Checker) Pool(ctx context.Context) *x509.CertPool {
	authorities, err := c.Certificates.Authorities(ctx)
	if err != nil {
		c.Logger.Error("reading the client certificate authorities failed", "error", err)
	}
	pool := x509.NewCertPool()
	for _, authority := range authorities {
		pool.AppendCertsFromPEM([]byte(authority.CertificatePEM))
	}
	return pool
}
