package http

import (
	"context"
	stdhttp "net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/setup"
)

// setupControl is what the hub knows about setups and the file it follows.
type setupControl struct {
	applying sync.Mutex
	// rehearsal is set for servers inside a transaction.
	rehearsal bool

	mu      sync.Mutex
	file    string
	checked time.Time
	problem string
	notes   []string
}

// setupApplied tells the running parts of the hub about a committed setup.
func (s *Server) setupApplied(ctx context.Context, run *setupRun) {
	ctx = context.WithoutCancel(ctx)
	s.auth.InvalidateAll()
	hosts := append(slices.Clone(run.before.hosts), run.after.hosts...)
	slices.Sort(hosts)
	if len(run.result.Changes) > 0 {
		for _, host := range slices.Compact(hosts) {
			if err := s.proxy.InvalidateHost(ctx, host); err != nil {
				s.logger.Warn("setup: a route could not be refreshed", "host", host, "error", err)
			}
		}
	}
	for _, replay := range run.live {
		if _, err := s.callHandler(ctx, replay.handler(s), stdhttp.MethodPatch, nil, replay.body); err != nil {
			s.logger.Warn("setup: settings could not be put into effect", "error", err)
		}
	}
	var actor *uint
	if user, ok := auth.UserFromContext(ctx); ok {
		actor = &user.ID
	}
	touched := map[string]bool{}
	for _, change := range run.result.Changes {
		touched[change.Section] = true
		id := change.ID
		_ = s.audit.Log(ctx, actor, "setup_"+change.Action, change.Section, &id, map[string]any{
			"name": change.Name, "fields": change.Fields, "file": run.opts.File,
		})
		if change.Section == setup.Domains && change.Action == setupCreate {
			if item, err := s.domains.GetByID(ctx, change.ID); err == nil {
				s.autoIssueCertificateForDomain(ctx, item, nil, true)
			}
		}
	}
	if touched[setup.Nodes] && s.tunnel != nil {
		_ = s.tunnel.ApplyPeers(ctx)
	}
	if (touched[setup.Ports] || touched[setup.Nodes]) && s.portForwarder != nil {
		if err := s.portForwarder.Sync(ctx); err != nil {
			s.logger.Warn("setup: port forwards could not be refreshed", "error", err)
		}
	}
}

const (
	setupFileCheck = 5 * time.Second
	setupFileRetry = time.Minute
	setupFileAgain = 10 * time.Minute
)

// FollowSetupFile applies the file now and whenever it changes. Without one,
// entries of a file that was followed before are free again.
func (s *Server) FollowSetupFile(ctx context.Context, path string) {
	if strings.TrimSpace(path) == "" {
		if _, err := s.setupMarks().Replace(ctx, nil); err != nil {
			s.logger.Warn("setup file: entries could not be released", "error", err)
		}
		return
	}
	last := s.applySetupFile(ctx, path, nil)
	go func() {
		ticker := time.NewTicker(setupFileCheck)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				last = s.applySetupFile(ctx, path, last)
			}
		}
	}()
}

// countryDatabaseEnabled lets a file turn on the database and use countries at
// once. Until it is loaded, services with such rules let nobody in.
func (s *Server) countryDatabaseEnabled() bool {
	settings, err := s.appSettings.Get(context.Background())
	return err == nil && settings.CountryDatabaseEnabled
}
