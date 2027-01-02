package acme

import (
	"context"
	"crypto/tls"
	"crypto/x509"
)

type clientCertificates struct {
	asks        func(ctx context.Context, host string) bool
	authorities func(ctx context.Context) *x509.CertPool
}

// SetClientCertificates tells which hosts ask visitors for a certificate and whose
// certificates they take. The proxy checks what arrives.
func (m *Manager) SetClientCertificates(asks func(ctx context.Context, host string) bool, authorities func(ctx context.Context) *x509.CertPool) {
	m.clientCerts = clientCertificates{asks: asks, authorities: authorities}
}

func (m *Manager) configForClient(base *tls.Config) func(*tls.ClientHelloInfo) (*tls.Config, error) {
	return func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		host := normalizeDomain(hello.ServerName)
		if host == "" || m.clientCerts.asks == nil {
			return nil, nil
		}
		ctx, cancel := context.WithTimeout(helloContext(hello), handshakeLookupTimeout)
		defer cancel()
		if !m.clientCerts.asks(ctx, host) {
			return nil, nil
		}
		config := base.Clone()
		config.ClientAuth = tls.RequestClientCert
		config.ClientCAs = m.clientCerts.authorities(ctx)
		// A resumed session would not ask again after a certificate was installed.
		config.SessionTicketsDisabled = true
		return config, nil
	}
}
