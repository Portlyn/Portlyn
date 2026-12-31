package geoip

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

const (
	refreshEvery  = 30 * time.Second
	checkEvery    = 24 * time.Hour
	checkSpread   = 2 * time.Hour
	freshFor      = 7 * 24 * time.Hour
	outdatedAfter = 45 * 24 * time.Hour
)

var retryAfter = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour}

// Config is what every hub on the same database reads.
type Config struct {
	Enabled bool
	// Path is an own country file on this host. It turns downloads off.
	Path string
	// Uploads holds the hash of each uploaded file. They turn downloads off.
	Uploads map[Kind]string
}

func (c Config) automatic() bool {
	return c.Enabled && c.Path == "" && len(c.Uploads) == 0
}

type Options struct {
	Dir    string
	Config func(context.Context) (Config, error)
	// Upload returns an uploaded file, packed with gzip.
	Upload func(context.Context, Kind) ([]byte, error)
	Client *http.Client
	Logger *slog.Logger

	sources  sources
	minNodes uint
	now      func() time.Time
}

// Updater keeps the files of a Lookup up to date. Each hub has its own copy.
type Updater struct {
	opts   Options
	lookup *Lookup
	wake   chan struct{}

	mu        sync.Mutex
	config    Config
	own       ownFile
	running   bool
	forced    bool
	cancel    context.CancelFunc
	problem   *Problem
	failures  int
	checkedAt time.Time
	nextCheck time.Time
	// skipped remembers a file that is older than the one in use.
	skipped map[Kind]string
}

func NewUpdater(lookup *Lookup, opts Options) *Updater {
	if opts.Client == nil {
		opts.Client = newClient()
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.sources.primary == nil {
		opts.sources = defaultSources
	}
	if opts.minNodes == 0 {
		opts.minNodes = minNodes
	}
	if opts.now == nil {
		opts.now = time.Now
	}
	return &Updater{opts: opts, lookup: lookup, wake: make(chan struct{}, 1), skipped: map[Kind]string{}}
}

// Start follows changes that other hubs make and downloads in the background.
func (u *Updater) Start(ctx context.Context) {
	if leftovers, err := filepath.Glob(filepath.Join(u.opts.Dir, "download-*")); err == nil {
		for _, path := range leftovers {
			_ = os.Remove(path)
		}
	}
	go func() {
		ticker := time.NewTicker(refreshEvery)
		defer ticker.Stop()
		for {
			if err := u.Refresh(ctx); err != nil && ctx.Err() == nil {
				u.opts.Logger.Warn("country database: reading the settings failed", "error", err)
			}
			if u.due() {
				u.update(ctx)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			case <-u.wake:
			}
		}
	}()
}

// UpdateNow asks for a check without waiting for it.
func (u *Updater) UpdateNow() {
	u.mu.Lock()
	if u.config.automatic() {
		u.forced, u.running, u.nextCheck = true, true, time.Time{}
	}
	u.mu.Unlock()
	u.wakeUp()
}

func (u *Updater) wakeUp() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

func (u *Updater) due() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.config.automatic() && !u.opts.now().Before(u.nextCheck)
}

// update looks for newer files. It is only called by one goroutine.
func (u *Updater) update(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	u.mu.Lock()
	if !u.config.automatic() {
		u.mu.Unlock()
		return
	}
	forced := u.forced
	u.forced, u.running, u.cancel = false, true, cancel
	u.mu.Unlock()

	var problem *Problem
	for _, kind := range kinds {
		if err := u.updateKind(ctx, kind, forced); err != nil {
			u.opts.Logger.Warn("country database: update failed", "file", string(kind), "error", err)
			if problem == nil {
				problem = asProblem(err, ProblemInvalid)
			}
		}
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	u.running, u.cancel = false, nil
	if errors.Is(ctx.Err(), context.Canceled) || !u.config.automatic() {
		return
	}
	now := u.opts.now()
	u.problem, u.checkedAt = problem, now
	if problem == nil {
		u.failures = 0
		u.nextCheck = now.Add(checkEvery + rand.N(checkSpread))
		return
	}
	u.nextCheck = now.Add(delayAfter(u.failures))
	u.failures++
}

func delayAfter(failures int) time.Duration {
	if failures < len(retryAfter) {
		return retryAfter[failures]
	}
	return checkEvery
}

func (u *Updater) updateKind(ctx context.Context, kind Kind, forced bool) error {
	current, now := u.lookup.get(kind), u.opts.now()
	if !forced && current.automatic() && now.Sub(current.builtAt) < freshFor {
		return nil
	}
	err := u.fetchPrimary(ctx, kind, current)
	if problem := (*Problem)(nil); errors.As(err, &problem) && problem.Code == ProblemInvalid {
		problem.Host = hostOf(u.opts.sources.primary[kind])
	}
	// The first source may answer and still have nothing but outdated data.
	if current = u.lookup.get(kind); current != nil && now.Sub(current.builtAt) < outdatedAfter {
		return err
	}
	if fallbackErr := u.fetchFallback(ctx, kind, now); fallbackErr != nil {
		u.opts.Logger.Warn("country database: the second source failed too", "file", string(kind), "error", fallbackErr)
		return err
	}
	u.opts.Logger.Warn("country database: using the second source", "file", string(kind), "error", err)
	return nil
}

func (u *Updater) fetchPrimary(ctx context.Context, kind Kind, current *file) error {
	sum, err := u.checksum(ctx, u.opts.sources.checksum[kind])
	if err != nil {
		return err
	}
	if current.automatic() && u.skipped[kind] == sum {
		return nil
	}
	if current != nil && current.sha256 == sum {
		u.trust(kind, current)
		return nil
	}
	address := u.opts.sources.primary[kind]
	path, got, err := u.download(ctx, address)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	if got != sum {
		return &Problem{Code: ProblemChecksum, Host: hostOf(address), err: errors.New("the file does not match its checksum")}
	}
	err = u.install(ctx, kind, path, got, SourcePrimary)
	if errors.Is(err, errNotNewer) {
		u.skipped[kind] = sum
		return nil
	}
	return err
}

// fetchFallback asks for the file of this month and then for the last one, new
// files appear in the course of the first day.
func (u *Updater) fetchFallback(ctx context.Context, kind Kind, now time.Time) error {
	month := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	path, sum, err := u.download(ctx, fmt.Sprintf(u.opts.sources.fallback[kind], month.Format("2006-01")))
	if problem := (*Problem)(nil); errors.As(err, &problem) && problem.Code == ProblemMissing {
		path, sum, err = u.download(ctx, fmt.Sprintf(u.opts.sources.fallback[kind], month.AddDate(0, -1, 0).Format("2006-01")))
	}
	if err != nil {
		return err
	}
	defer os.Remove(path)
	return u.install(ctx, kind, path, sum, SourceFallback)
}

// trust names the source of a file that somebody uploaded before.
func (u *Updater) trust(kind Kind, current *file) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if current.automatic() || !u.config.automatic() {
		return
	}
	u.lookup.set(kind, newFile(current.reader, current.sha256, SourcePrimary))
}

var errNotNewer = errors.New("the file is not newer than the one in use")

// install checks a downloaded file and puts it in place of the current one.
func (u *Updater) install(ctx context.Context, kind Kind, path, sum, source string) error {
	reader, err := maxminddb.Open(path)
	if err != nil {
		return &Problem{Code: ProblemInvalid, err: err}
	}
	found, err := inspect(reader, u.opts.minNodes, u.opts.now())
	if err != nil {
		return &Problem{Code: ProblemInvalid, err: err}
	}
	if found != kind {
		return &Problem{Code: ProblemInvalid, err: fmt.Errorf("the file is about %s", found)}
	}
	next := newFile(reader, sum, source)

	u.mu.Lock()
	defer u.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if current := u.lookup.get(kind); current.automatic() {
		if !next.builtAt.After(current.builtAt) {
			return errNotNewer
		}
		if reader.Metadata.NodeCount < current.reader.Metadata.NodeCount/2 {
			return &Problem{Code: ProblemInvalid, err: errors.New("the file is much smaller than the one before")}
		}
	}
	return u.replace(kind, path, next)
}

// replace needs the lock.
func (u *Updater) replace(kind Kind, path string, next *file) error {
	if err := os.Rename(path, u.path(kind)); err != nil {
		return &Problem{Code: ProblemDisk, err: err}
	}
	if dir, err := os.Open(u.opts.Dir); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	u.lookup.set(kind, next)
	u.opts.Logger.Info("country database: loaded", "file", string(kind), "source", next.source, "built_at", next.builtAt)
	return nil
}

func (u *Updater) path(kind Kind) string {
	return filepath.Join(u.opts.Dir, string(kind)+".mmdb")
}
