// Package firststart answers in place of the hub until the first account exists.
package firststart

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/config"
	"portlyn/internal/rate"
	"portlyn/internal/store"
)

type Options struct {
	Config config.Config
	DB     *gorm.DB
	// Pages holds the dashboard, of which only the setup page is served.
	Pages  http.Handler
	Logger *slog.Logger
}

type Server struct {
	db       *gorm.DB
	pages    http.Handler
	logger   *slog.Logger
	code     codeHash
	attempts *rate.LocalLimiter
	done     chan struct{}
	// fixedAddress is set by FRONTEND_BASE_URL.
	fixedAddress string

	// mu makes sure that only one setup runs at a time.
	mu       sync.Mutex
	cfg      config.Config
	finished bool
}

// Needed is true for a hub that nobody can sign in to and that gets no account
// by itself.
func Needed(ctx context.Context, cfg config.Config, db *gorm.DB) (bool, error) {
	if (cfg.AdminEmail != "" && strings.TrimSpace(cfg.AdminPassword) != "") || cfg.OIDC.Enabled {
		return false, nil
	}
	return withoutAccount(ctx, db)
}

func withoutAccount(ctx context.Context, db *gorm.DB) (bool, error) {
	count, err := store.NewUserStore(db).Count(ctx)
	return count == 0, err
}

// New returns the server and the code that it asks for.
func New(options Options) (*Server, string) {
	code, hash := newCode()
	fixed := ""
	if !options.Config.FrontendBaseURLDefault {
		fixed = options.Config.FrontendBaseURL
	}
	return &Server{
		fixedAddress: fixed,
		db:           options.DB,
		cfg:          options.Config,
		pages:        options.Pages,
		logger:       options.Logger,
		code:         hash,
		attempts:     rate.NewLocalLimiter(),
		done:         make(chan struct{}),
	}, code
}

// Run serves the setup until there is an account. It returns the settings to
// go on with, a restored backup brings other keys.
func (s *Server) Run(ctx context.Context) (config.Config, error) {
	server := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10}
	failed := make(chan error, 2)
	for _, address := range []string{s.cfg.ProxyHTTPAddr, s.cfg.HTTPAddr} {
		listener, err := net.Listen("tcp", address)
		if err != nil {
			_ = server.Close()
			return s.cfg, err
		}
		go func() {
			if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
				failed <- err
			}
		}()
	}
	err := s.wait(ctx, failed)
	stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if server.Shutdown(stopping) != nil {
		_ = server.Close()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg, err
}

func (s *Server) wait(ctx context.Context, failed <-chan error) error {
	check := time.NewTicker(5 * time.Second)
	defer check.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failed:
			return err
		case <-s.done:
			return nil
		case <-check.C:
			// Another hub on the same database may have been faster.
			if empty, err := withoutAccount(ctx, s.db); err == nil && !empty && s.mu.TryLock() {
				s.finish()
				s.mu.Unlock()
			}
		}
	}
}

func (s *Server) finish() {
	if !s.finished {
		s.finished = true
		close(s.done)
	}
}
