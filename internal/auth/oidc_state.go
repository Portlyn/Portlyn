package auth

import (
	"crypto/hmac"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const oidcStateTTL = 10 * time.Minute

const (
	purposeSignIn  = "sign_in"
	purposeTest    = "test"
	purposeConnect = "connect"
)

// stateClaims travel through the provider and come back signed.
type stateClaims struct {
	Nonce      string `json:"nonce"`
	Next       string `json:"next,omitempty"`
	Browser    string `json:"browser"`
	Purpose    string `json:"purpose"`
	ProviderID uint   `json:"provider"`
	// UserID is who started a test or a connection, only they can finish it.
	UserID uint `json:"user,omitempty"`
	jwt.RegisteredClaims
}

func signState(claims stateClaims, browser string, secret []byte) (string, error) {
	claims.Browser = hashToken(browser)
	claims.ExpiresAt = jwt.NewNumericDate(time.Now().UTC().Add(oidcStateTTL))
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(secret)
}

func parseState(state, browser string, secret []byte) (*stateClaims, error) {
	parsed, err := jwt.ParseWithClaims(state, &stateClaims{}, func(token *jwt.Token) (any, error) {
		if token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
			return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
		}
		return secret, nil
	})
	if err != nil {
		return nil, ErrOIDCStateRejected
	}
	claims, ok := parsed.Claims.(*stateClaims)
	if !ok || !parsed.Valid || browser == "" || !hmac.Equal([]byte(claims.Browser), []byte(hashToken(browser))) {
		return nil, ErrOIDCStateRejected
	}
	return claims, nil
}

// rememberBrowser ties the sign-in to the browser that starts it. Otherwise a
// prepared link could sign somebody in to the account of a stranger.
func rememberBrowser(w http.ResponseWriter, r *http.Request, secure bool) (string, error) {
	// Tabs share the value, so each of them can finish.
	browser := oidcBrowser(r, secure)
	if browser == "" {
		var err error
		if browser, err = randomCode(32); err != nil {
			return "", err
		}
	}
	http.SetCookie(w, &http.Cookie{
		Name:     oidcCookieName(secure),
		Value:    browser,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
		MaxAge:   int(oidcStateTTL.Seconds()),
	})
	return browser, nil
}

// The prefix keeps services on neighbouring subdomains from setting this cookie.
func oidcCookieName(secure bool) string {
	if secure {
		return "__Host-portlyn_oidc"
	}
	return "portlyn_oidc"
}

func oidcBrowser(r *http.Request, secure bool) string {
	cookie, err := r.Cookie(oidcCookieName(secure))
	if err != nil {
		return ""
	}
	return cookie.Value
}

func sanitizeNext(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "/services"
	}
	if !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
		return "/services"
	}
	for _, r := range value {
		if r <= ' ' || r == 0x7f || r == '\\' {
			return "/services"
		}
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.IsAbs() || parsed.Scheme != "" || parsed.Host != "" || parsed.User != nil {
		return "/services"
	}
	return value
}
