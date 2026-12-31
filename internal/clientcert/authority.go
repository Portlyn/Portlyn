package clientcert

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"time"

	"software.sslmate.com/src/go-pkcs12"

	"portlyn/internal/domain"
)

const authorityYears = 20

// NewAuthority makes an authority of the hub's own.
func NewAuthority(name string, now time.Time) (*domain.ClientAuthority, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, "", err
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		// Browsers offer certificates by the name of the authority, so it is unique.
		Subject:               pkix.Name{CommonName: name + " " + serial.Text(16)[:8]},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(authorityYears, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		return nil, "", err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, "", err
	}
	return &domain.ClientAuthority{
		Name:           name,
		CertificatePEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		ExpiresAt:      template.NotAfter.UTC(),
	}, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})), nil
}

// ParseAuthority checks what an admin uploads. The key is optional.
func ParseAuthority(certificatePEM, keyPEM string, now time.Time) (*domain.ClientAuthority, error) {
	certs, err := parseCertificates(certificatePEM)
	if err != nil {
		return nil, err
	}
	var canonical strings.Builder
	for _, cert := range certs {
		if !cert.BasicConstraintsValid || !cert.IsCA || cert.KeyUsage != 0 && cert.KeyUsage&x509.KeyUsageCertSign == 0 {
			return nil, errors.New("this is not the certificate of an authority")
		}
		canonical.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
	}
	if now.After(certs[0].NotAfter) {
		return nil, errors.New("this authority has expired")
	}
	if strings.TrimSpace(keyPEM) != "" {
		if _, err := tls.X509KeyPair([]byte(canonical.String()), []byte(keyPEM)); err != nil {
			return nil, errors.New("the private key does not belong to the certificate")
		}
	}
	name := certs[0].Subject.CommonName
	if name == "" {
		name = certs[0].Subject.String()
	}
	return &domain.ClientAuthority{Name: shorten(name), CertificatePEM: canonical.String(), ExpiresAt: certs[0].NotAfter.UTC(), Uploaded: true}, nil
}

func parseCertificates(value string) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate
	for rest := []byte(value); ; {
		var block *pem.Block
		if block, rest = pem.Decode(rest); block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, errors.New("the certificate cannot be read")
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return nil, errors.New("no certificate found")
	}
	return certs, nil
}

// Issue makes a certificate and the locked file with its key, the hub keeps no key.
func Issue(authority domain.ClientAuthority, keyPEM, name, password string, now, until time.Time) (*domain.ClientCertificate, []byte, error) {
	pair, err := tls.X509KeyPair([]byte(authority.CertificatePEM), []byte(keyPEM))
	if err != nil {
		return nil, nil, err
	}
	parent, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, nil, err
	}
	if until.After(parent.NotAfter) {
		until = parent.NotAfter
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := newSerial()
	if err != nil {
		return nil, nil, err
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: name},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              until,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, parent, key.Public(), pair.PrivateKey.(crypto.Signer))
	if err != nil {
		return nil, nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	// Phones and older computers read nothing newer. The random password makes up
	// for the weak cipher.
	file, err := pkcs12.LegacyDES.Encode(key, leaf, nil, password)
	if err != nil {
		return nil, nil, err
	}
	return &domain.ClientCertificate{Name: name, AuthorityID: authority.ID, Fingerprint: Fingerprint(leaf), Identity: identity(leaf), ExpiresAt: leaf.NotAfter.UTC()}, file, nil
}

func newSerial() (*big.Int, error) {
	value := make([]byte, 16)
	_, err := rand.Read(value)
	value[0] = value[0]&0x7f | 0x40
	return new(big.Int).SetBytes(value), err
}

// NewPassword has 80 random bits and no letters that look alike.
func NewPassword() string {
	const letters = "abcdefghijkmnpqrstuvwxyz23456789"
	value := make([]byte, 16)
	_, _ = rand.Read(value)
	var out strings.Builder
	for i, b := range value {
		if i > 0 && i%4 == 0 {
			out.WriteByte('-')
		}
		out.WriteByte(letters[b%32])
	}
	return out.String()
}
