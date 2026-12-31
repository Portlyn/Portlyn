package http

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	stdhttp "net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
	"gorm.io/gorm"

	"portlyn/internal/audit"
	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/setup"
	"portlyn/internal/store"
	"portlyn/internal/tunnel"
)

type SetupOptions struct {
	DryRun bool
	// Prune deletes what is missing in the sections of the file.
	Prune bool
	// File is the name of the file the hub follows. Its entries get locked.
	File string
}

type SetupResult struct {
	Applied bool          `json:"applied"`
	Changes []SetupChange `json:"changes"`
	Notes   []string      `json:"notes"`
}

type setupError struct {
	problems []string
}

func (e *setupError) Error() string { return strings.Join(e.problems, "\n") }

var errSetupRollback = errors.New("nothing to keep")

type quietAudit struct{}

func (quietAudit) WriteEvent(context.Context, audit.AuditEvent) error { return nil }

// NewSetupServer makes a server that can only read and apply setups. The
// command line uses it while the hub is stopped.
func NewSetupServer(cfg config.Config, logger *slog.Logger, db *gorm.DB) (*Server, error) {
	return (&Server{cfg: cfg, logger: logger}).within(db, (*tunnel.Manager)(nil).Rehearsal())
}

type rehearsal func(tunnel.NodeRepo, tunnel.ClientRepo, tunnel.SettingsRepo) *tunnel.Manager

// within returns a server that works inside a transaction and touches nothing
// that is running. Its handlers check and store like those of the hub.
func (s *Server) within(tx *gorm.DB, rehearse rehearsal) (*Server, error) {
	settings := store.NewAppSettingsStore(tx)
	settings.SetDataEncryptionSecrets(s.cfg.DataEncryptionSecrets())
	users, groups, nodes, clients := store.NewUserStore(tx), store.NewGroupStore(tx), store.NewNodeStore(tx), store.NewClientStore(tx)
	loginTokens, sessions, services := store.NewLoginTokenStore(tx), store.NewSessionStore(tx), store.NewServiceStore(tx)
	authService, err := auth.NewService(users, groups, loginTokens, sessions, settings,
		s.cfg.JWTSigningSecret, s.cfg.SessionBridgeSecret, s.cfg.OIDCStateSecret, s.cfg.MFAEncryptionSecret,
		s.cfg.JWTIssuer, s.cfg.FrontendBaseURL, s.cfg.TokenTTL, s.cfg.RefreshTokenTTL, s.cfg.OIDC, s.cfg.OTP,
		s.cfg.RouteAuthTTL, s.cfg.AuthRateLimit, s.cfg.AuthCacheTTL, s.cfg.AllowInsecureDevMode, nil)
	if err != nil {
		return nil, err
	}
	authService.SetSignInProviderStore(store.NewSignInProviderStore(tx, s.cfg.DataEncryptionSecrets()))
	quiet := audit.NewLogger(quietAudit{})
	routes := proxy.NewManager(store.NewRoutingStore(tx), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(),
		authService, quiet, s.logger, nil, proxy.ManagerOptions{ServiceDeploymentStore: services})
	out := NewServer(s.cfg, s.logger, tx, authService, quiet, nil, routes, users, groups, nodes,
		clients, store.NewDomainStore(tx), store.NewCertificateStore(tx), store.NewDNSProviderStore(tx),
		store.NewServiceGroupStore(tx), services, settings, loginTokens, nil, sessions, store.NewNodeEnrollmentTokenStore(tx),
		store.NewAuditWebhookStore(tx), store.NewExposureReportStore(tx), nil, nil, nil, nil, nil)
	out.tunnel = rehearse(nodes, clients, settings)
	out.inContainer = s.inContainer
	if s.lookupHost != nil {
		out.lookupHost = s.lookupHost
	}
	out.auditWebhooks.SetDataEncryptionSecrets(s.cfg.DataEncryptionSecrets())
	out.setup.rehearsal = true
	return out, nil
}

// ApplySetup makes the hub match the file, completely or not at all.
func (s *Server) ApplySetup(ctx context.Context, file *setup.File, opts SetupOptions) (*SetupResult, error) {
	s.setup.applying.Lock()
	defer s.setup.applying.Unlock()

	lookUpTargets(ctx, file)
	run, err := s.storeSetup(ctx, file, opts)
	if err != nil && !errors.Is(err, errSetupRollback) {
		return nil, err
	}
	run.result.Applied = err == nil
	if run.result.Applied && !s.setup.rehearsal {
		s.setupApplied(ctx, run)
	}
	return &run.result, nil
}

func (s *Server) storeSetup(ctx context.Context, file *setup.File, opts SetupOptions) (*setupRun, error) {
	rehearse := s.tunnel.Rehearsal()
	s.blocking.Lock()
	defer s.blocking.Unlock()
	s.routes.Lock()
	defer s.routes.Unlock()
	var run *setupRun
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if run, err = s.newSetupRun(ctx, tx, rehearse, file, opts); err != nil {
			return err
		}
		return run.do()
	})
	return run, err
}

type setupRun struct {
	ctx    context.Context
	s      *Server
	file   *setup.File
	opts   SetupOptions
	before *setupState
	after  *setupState
	marks  *store.SetupFileStore
	locked []domain.SetupFileEntry
	// passwordsOff waits until the providers are there.
	passwordsOff bool

	ids      map[string]map[string]uint
	seen     map[string]map[uint]bool
	listed   map[string]bool
	secrets  map[string][]string
	live     []func(context.Context, *Server) error
	problems []string
	result   SetupResult
}

func (s *Server) newSetupRun(ctx context.Context, tx *gorm.DB, rehearse rehearsal, file *setup.File, opts SetupOptions) (*setupRun, error) {
	marks := store.NewSetupFileStore(tx)
	if err := marks.Lock(ctx); err != nil {
		return nil, err
	}
	inside, err := s.within(tx, rehearse)
	if err != nil {
		return nil, err
	}
	inside.geoip = s.geoip
	run := &setupRun{
		ctx: ctx, s: inside, file: file, opts: opts, marks: marks,
		ids: map[string]map[string]uint{}, seen: map[string]map[uint]bool{}, listed: map[string]bool{}, secrets: map[string][]string{},
		result: SetupResult{Changes: []SetupChange{}, Notes: []string{}},
	}
	if run.before, err = inside.readSetup(ctx); err != nil {
		return nil, err
	}
	if run.locked, err = marks.List(ctx); err != nil {
		return nil, err
	}
	for i := range setupKinds {
		kind := &setupKinds[i]
		run.ids[kind.section], run.seen[kind.section] = map[string]uint{}, map[uint]bool{}
		for _, item := range run.before.items[kind.section] {
			run.learn(kind, item.name(kind), item.id)
		}
	}
	return run, nil
}

// learn remembers the ID behind a name. A name that is used twice has none.
func (r *setupRun) learn(kind *setupKind, name string, id uint) {
	key := nameKey(kind.section, name)
	if other, taken := r.ids[kind.section][key]; taken && other != id {
		id = 0
	}
	r.ids[kind.section][key] = id
}

func nameKey(section, name string) string {
	name = strings.TrimSpace(name)
	if section == setup.Users || section == setup.Domains || section == setup.SignInProviders {
		return strings.ToLower(name)
	}
	return name
}

func (r *setupRun) do() error {
	r.applySettings()
	for i := range setupKinds {
		if err := r.applySection(&setupKinds[i]); err != nil {
			// A known problem can be the reason for the internal error.
			if len(r.problems) > 0 {
				break
			}
			return err
		}
	}
	if len(r.problems) == 0 && r.passwordsOff {
		r.turnPasswordsOff()
	}
	if len(r.problems) == 0 && r.opts.Prune {
		for i := len(setupKinds) - 1; i >= 0; i-- {
			r.prune(&setupKinds[i])
		}
	}
	if len(r.problems) > 0 {
		return &setupError{problems: r.problems}
	}
	var err error
	if r.after, err = r.s.readSetup(r.ctx); err != nil {
		return err
	}
	r.result.Changes = r.changes()
	if r.opts.File == "" {
		if r.refuseLocked(); len(r.problems) > 0 {
			return &setupError{problems: r.problems}
		}
	}
	marked := false
	if r.opts.File != "" && !r.opts.DryRun {
		if marked, err = r.marks.Replace(r.ctx, r.marksOfFile()); err != nil {
			return err
		}
	}
	if r.opts.DryRun || (len(r.result.Changes) == 0 && !marked) {
		return errSetupRollback
	}
	return nil
}

func (r *setupRun) problem(kind *setupKind, name, text string) {
	r.problems = append(r.problems, strings.TrimSpace(kind.word+" "+name)+": "+text)
}

func (r *setupRun) refuseLocked() {
	for _, change := range r.result.Changes {
		index := slices.IndexFunc(r.locked, func(item domain.SetupFileEntry) bool {
			if change.Section == setup.Settings {
				return item.Section == setup.Settings && item.Key == change.Name
			}
			return item.Section == change.Section && item.TargetID == change.ID
		})
		if index >= 0 && change.Action != setupCreate {
			r.problems = append(r.problems, fmt.Sprintf("%s %s comes from %s, change it there", change.Kind, change.Name, r.locked[index].File))
		}
	}
}

func (r *setupRun) marksOfFile() []domain.SetupFileEntry {
	var out []domain.SetupFileEntry
	for key := range r.file.Settings {
		out = append(out, domain.SetupFileEntry{Section: setup.Settings, Key: key, File: r.opts.File})
	}
	for section, ids := range r.seen {
		for id := range ids {
			out = append(out, domain.SetupFileEntry{Section: section, TargetID: id, File: r.opts.File})
		}
	}
	return out
}

func (r *setupRun) prune(kind *setupKind) {
	if _, listed := r.file.Entries[kind.section]; !listed {
		return
	}
	for _, item := range r.before.items[kind.section] {
		if item.foreign || r.seen[kind.section][item.id] {
			continue
		}
		if _, err := r.call(kind.remove, stdhttp.MethodDelete, map[string]uint{"id": item.id}, nil); err != nil {
			r.problem(kind, item.name(kind), err.Error())
		}
	}
}

// call runs a handler of the API, so that files obey the same rules.
func (r *setupRun) call(handler func(*Server) stdhttp.HandlerFunc, method string, ids map[string]uint, body any) (map[string]any, error) {
	return r.s.callHandler(r.ctx, handler(r.s), method, ids, body)
}

func (s *Server) callHandler(ctx context.Context, handler stdhttp.HandlerFunc, method string, ids map[string]uint, body any) (_ map[string]any, err error) {
	// Nothing else would keep a panic from ending the hub when it follows a file.
	defer func() {
		if reason := recover(); reason != nil {
			s.logger.Error("setup: a request panicked", "error", reason, "stack", string(debug.Stack()))
			err = errInternalSetup
		}
	}()
	route := chi.NewRouteContext()
	for name, id := range ids {
		route.URLParams.Add(name, fmt.Sprint(id))
	}
	request, err := newSetupRequest(context.WithValue(ctx, chi.RouteCtxKey, route), method, body)
	if err != nil {
		return nil, err
	}
	answer := &setupAnswer{header: stdhttp.Header{}, status: stdhttp.StatusOK}
	handler(answer, request)
	return answer.result()
}

// lookUpTargets asks for the addresses of all targets at once beforehand. The
// transaction would otherwise keep the database waiting for the name server.
func lookUpTargets(ctx context.Context, file *setup.File) {
	limit := make(chan struct{}, 16)
	var wg sync.WaitGroup
	lookUp := func(value any) {
		target, ok := value.(string)
		if !ok {
			return
		}
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			if ctx.Err() == nil {
				_ = validateServiceTargetURL(target)
			}
		})
	}
	for _, entry := range file.Entries[setup.Services] {
		lookUp(entry["target_url"])
		targets, _ := entry["targets"].([]any)
		for _, target := range targets[:min(len(targets), 10)] {
			if fields, ok := target.(map[string]any); ok {
				lookUp(fields["url"])
			}
		}
	}
	for _, entry := range file.Entries[setup.Webhooks] {
		lookUp(entry["url"])
	}
	wg.Wait()
}
