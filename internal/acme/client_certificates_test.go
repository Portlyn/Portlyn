package acme

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"
	"testing"
	"time"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
)

func TestOnlySomeHostsAskForAClientCertificate(t *testing.T) {
	hub := newTestHub(t)
	authority, key, err := clientcert.NewAuthority("Portlyn", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	asks := true
	hub.SetClientCertificates(func(_ context.Context, host string) bool {
		return asks && host == "photos.example.com"
	}, func(context.Context) *x509.CertPool {
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM([]byte(authority.CertificatePEM))
		return pool
	})
	own, err := tls.X509KeyPair([]byte(authority.CertificatePEM), []byte(key))
	if err != nil {
		t.Fatal(err)
	}
	server := hub.TLSConfig()
	sessions := tls.NewLRUClientSessionCache(4)
	connect := func(host string) (asked bool, state tls.ConnectionState) {
		t.Helper()
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		done := make(chan tls.ConnectionState, 1)
		go func() {
			raw, err := listener.Accept()
			if err != nil {
				return
			}
			conn := tls.Server(raw, server)
			defer conn.Close()
			_, _ = conn.Write([]byte("x"))
			done <- conn.ConnectionState()
		}()
		conn, err := tls.Dial("tcp", listener.Addr().String(), &tls.Config{
			ServerName:         host,
			InsecureSkipVerify: true,
			ClientSessionCache: sessions,
			GetClientCertificate: func(info *tls.CertificateRequestInfo) (*tls.Certificate, error) {
				asked = true
				if err := info.SupportsCertificate(&own); err != nil {
					t.Errorf("the authority is not announced: %v", err)
				}
				return &own, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_, _ = conn.Read(make([]byte, 1))
		return asked, <-done
	}

	if asked, _ := connect("blog.example.com"); asked {
		t.Error("another host asks as well")
	}
	asks = false
	if asked, _ := connect("photos.example.com"); asked {
		t.Error("asks without a reason")
	}
	asks = true
	for range 2 {
		asked, state := connect("photos.example.com")
		if !asked || len(state.PeerCertificates) != 1 || state.DidResume {
			t.Errorf("asked %v, got %d certificates, resumed %v", asked, len(state.PeerCertificates), state.DidResume)
		}
	}
	if domain.ClientCertDemand("session", domain.JSONObject{"client_cert": "later"}) != domain.ClientCertRequired {
		t.Error("a demand from a newer hub is ignored")
	}
}
