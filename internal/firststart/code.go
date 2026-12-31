package firststart

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"strings"
	"time"

	"portlyn/internal/rate"
)

const (
	codeHeader    = "X-Setup-Code"
	codeAttempts  = 10
	attemptWindow = time.Minute
)

type codeHash [sha256.Size]byte

func newCode() (string, codeHash) {
	code := rand.Text()
	return code, sha256.Sum256([]byte(code))
}

func (h codeHash) matches(code string) bool {
	given := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return subtle.ConstantTimeCompare(h[:], given[:]) == 1
}

// withCode lets nobody through who does not have the code from the log.
func (s *Server) withCode(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		address, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			address = r.RemoteAddr
		}
		if allowed, _, _, _ := s.attempts.Allow(r.Context(), rate.ClientNetwork(address), codeAttempts, attemptWindow); !allowed {
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, wait a minute")
			return
		}
		if !s.code.matches(r.Header.Get(codeHeader)) {
			writeError(w, http.StatusForbidden, "invalid_setup_code", "the setup code is not valid")
			return
		}
		_ = s.attempts.Refund(r.Context(), address)
		next(w, r)
	}
}
