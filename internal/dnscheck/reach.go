package dnscheck

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const (
	reachPath    = "/.well-known/portlyn-reach/"
	reachTimeout = 4 * time.Second
	nonceLength  = 32
)

// Reach proves that a request to a name ends at this hub, or at another one with
// the same secret. It answers and asks the way the certificate authority does:
// over port 80, following redirects to HTTPS without looking at the certificate.
type Reach struct{ key []byte }

func NewReach(secret string) Reach {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("portlyn reach"))
	return Reach{key: mac.Sum(nil)}
}

func (r Reach) answer(nonce string) string {
	mac := hmac.New(sha256.New, r.key)
	mac.Write([]byte(nonce))
	return hex.EncodeToString(mac.Sum(nil))
}

// Handler answers the question of the hub to itself and passes on the rest.
func (r Reach) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		nonce, ok := strings.CutPrefix(request.URL.Path, reachPath)
		if !ok || request.Method != http.MethodGet || !isNonce(nonce) {
			next.ServeHTTP(w, request)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, r.answer(nonce))
	})
}

func (r Reach) Try(ctx context.Context, name string, address netip.Addr) bool {
	return r.try(ctx, name, address, "80")
}

func (r Reach) try(ctx context.Context, name string, address netip.Addr, port string) bool {
	raw := make([]byte, nonceLength/2)
	if _, err := rand.Read(raw); err != nil {
		return false
	}
	nonce := hex.EncodeToString(raw)
	ctx, cancel := context.WithTimeout(ctx, reachTimeout)
	defer cancel()

	dialer := &net.Dialer{Timeout: reachTimeout}
	transport := &http.Transport{
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true, ServerName: name},
		DialContext: func(ctx context.Context, network, target string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(target)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(address.String(), port))
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(request *http.Request, via []*http.Request) error {
		usual := request.URL.Port() == "" || request.URL.Port() == "80" || request.URL.Port() == "443"
		if len(via) > 3 || !usual || !strings.EqualFold(request.URL.Hostname(), name) {
			return errors.New("the redirect leads away")
		}
		return nil
	}}
	target := "http://" + name
	if port != "80" {
		target += ":" + port
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target+reachPath+nonce, nil)
	if err != nil {
		return false
	}
	response, err := client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 256))
	return err == nil && hmac.Equal([]byte(strings.TrimSpace(string(body))), []byte(r.answer(nonce)))
}

func isNonce(value string) bool {
	if len(value) != nonceLength {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
