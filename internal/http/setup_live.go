package http

import (
	"context"
	"fmt"
	stdhttp "net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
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
	for _, putIntoEffect := range run.live {
		if err := putIntoEffect(ctx, s); err != nil {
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
	}
	for _, change := range run.result.Changes {
		at := slices.IndexFunc(change.Fields, func(field SetupFieldChange) bool { return field.Name == dockerLabels })
		if change.Section != setup.Nodes || at < 0 {
			continue
		}
		if err := s.useLabels(ctx, change.ID, change.Fields[at].To == "on"); err != nil {
			s.logger.Warn("setup: the services of containers could not be refreshed", "node_id", change.ID, "error", err)
		}
	}
	if touched[setup.Networks] {
		s.refreshNetworks(ctx)
	}
	s.setupCertificates(ctx, run.result.Changes)
	s.setupPeople(ctx, run)
	// The devices of a person end with the person.
	if (touched[setup.Nodes] || touched[setup.Users]) && s.tunnel != nil {
		for _, change := range run.result.Changes {
			if change.Section == setup.Nodes && change.Action == setupDelete {
				at := slices.IndexFunc(run.before.nodes, func(node domain.Node) bool { return node.ID == change.ID })
				s.tellRemoved(ctx, &run.before.nodes[at])
			}
		}
		if err := s.tunnel.ApplyPeers(ctx); err != nil {
			s.logger.Warn("setup: the tunnel could not be refreshed", "error", err)
		}
		if err := s.tunnel.WriteServerConfig(ctx); err != nil {
			s.logger.Warn("setup: the tunnel server config could not be written", "error", err)
		}
	}
	s.nodeChanges.request()
	if (touched[setup.Ports] || touched[setup.Nodes]) && s.portForwarder != nil {
		if err := s.portForwarder.Sync(ctx); err != nil {
			s.logger.Warn("setup: port forwards could not be refreshed", "error", err)
		}
	}
}

// setupCertificates checks new DNS providers and requests what domains and
// services lack. The rehearsal must not do either.
func (s *Server) setupCertificates(ctx context.Context, changes []SetupChange) {
	ensure := func(created []domain.Certificate, err error) {
		if err != nil {
			s.logger.Warn("setup: certificates could not be requested", "error", err)
		}
		for _, certificate := range created {
			_ = s.audit.Log(ctx, nil, "auto_create", "certificate", &certificate.ID, map[string]any{
				"certificate_id": certificate.ID, "domain": certificate.PrimaryDomain, "trigger": "setup",
			})
		}
	}
	for _, change := range changes {
		if change.Action == setupDelete {
			continue
		}
		switch change.Section {
		case setup.DNSProviders:
			if item, err := s.dnsProviders.GetByID(ctx, change.ID); err == nil && item.IsActive {
				if err := s.checkDNSProvider(ctx, item); err != nil {
					s.logger.Warn("setup: a DNS provider could not be checked", "dns_provider_id", item.ID, "error", err)
				}
			}
		case setup.Domains:
			if item, err := s.domains.GetByID(ctx, change.ID); err == nil && s.acme != nil {
				ensure(s.acme.EnsureDomain(ctx, *item))
			}
		case setup.Services:
			if item, err := s.services.GetByID(ctx, change.ID); err == nil && s.acme != nil {
				ensure(s.acme.EnsureService(ctx, *item))
			}
		}
	}
}

// replaySettings gives stored settings to the handler of the API once more,
// this time in the running hub.
func replaySettings(handler func(*Server, stdhttp.ResponseWriter, *stdhttp.Request)) func(context.Context, *Server, *setupRun, map[string]any) error {
	return func(ctx context.Context, s *Server, _ *setupRun, body map[string]any) error {
		_, err := s.callHandler(ctx, func(w stdhttp.ResponseWriter, r *stdhttp.Request) { handler(s, w, r) }, stdhttp.MethodPatch, nil, body)
		return err
	}
}

func switchTunnel(ctx context.Context, s *Server, run *setupRun, _ map[string]any) error {
	if s.tunnel == nil {
		return nil
	}
	return s.tunnel.Switch(ctx, run.before.stored, run.before.nodes)
}

// setupPeople ends the connections of closed accounts and asks new sign-in
// providers, which may only answer once their own service is there.
func (s *Server) setupPeople(ctx context.Context, run *setupRun) {
	for _, change := range run.result.Changes {
		switch change.Section {
		case setup.Users:
			closed := slices.ContainsFunc(change.Fields, func(field SetupFieldChange) bool { return field.Name == "active" && field.To != "on" })
			if change.Action == setupDelete || closed {
				s.proxy.EndConnections(change.ID)
			}
		case setup.SignInProviders:
			item, err := s.auth.SignInProviderByID(ctx, change.ID)
			if change.Action == setupDelete || err != nil || !item.Enabled {
				continue
			}
			if err := s.auth.Discover(ctx, item); err != nil {
				run.note(fmt.Sprintf("sign-in provider %s: %s", item.Name, err))
				continue
			}
			if err := s.auth.SignInProviders().UpdateColumns(ctx, item.ID, map[string]any{"issuer_url": item.IssuerURL, "end_session_url": item.EndSessionURL}); err != nil {
				s.logger.Warn("setup: a sign-in provider could not be updated", "error", err)
			}
		}
	}
}

func moveDashboardSetup(ctx context.Context, s *Server, _ *setupRun, body map[string]any) error {
	if _, moved := body["frontend_base_url"]; !moved {
		return nil
	}
	s.ApplyDashboardAddress(ctx)
	request, err := newSetupRequest(ctx, stdhttp.MethodPatch, nil)
	if err == nil {
		s.requestDashboardCertificate(request)
	}
	return err
}

func applyHTTPSSetup(ctx context.Context, s *Server, _ *setupRun, body map[string]any) error {
	_, addresses := body["public_addresses"]
	_, email := body["acme_email"]
	s.applyHTTPSSettings(ctx, addresses, email)
	return nil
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
