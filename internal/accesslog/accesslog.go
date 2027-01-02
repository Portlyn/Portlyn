// Package accesslog keeps the requests that visitors make, in daily files that
// the dashboard can search, or in memory when there is no place for files.
package accesslog

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Entry struct {
	Time       time.Time `json:"time"`
	RequestID  string    `json:"request_id"`
	Method     string    `json:"method"`
	Host       string    `json:"host"`
	Path       string    `json:"path"`
	Status     int       `json:"status"`
	LatencyMs  int64     `json:"latency_ms"`
	Bytes      int       `json:"bytes"`
	BytesIn    int64     `json:"bytes_in,omitempty"`
	RemoteAddr string    `json:"remote_addr"`
	PeerAddr   string    `json:"peer_addr"`
	UserAgent  string    `json:"user_agent"`
	Referer    string    `json:"referer,omitempty"`
	Outcome    string    `json:"outcome"`
	Reason     string    `json:"reason"`
	// Way is what let the visitor in, like account, device, key or link.
	Way         string `json:"way,omitempty"`
	ServiceID   uint   `json:"service_id,omitempty"`
	ServiceName string `json:"service_name,omitempty"`
	UserID      *uint  `json:"user_id,omitempty"`
	UserEmail   string `json:"user_email,omitempty"`
	KeyName     string `json:"key_name,omitempty"`
	AccessRule  string `json:"access_rule,omitempty"`
	Country     string `json:"country,omitempty"`
	ASN         uint32 `json:"asn,omitempty"`
	Operator    string `json:"operator,omitempty"`
	ClientCert  string `json:"client_cert,omitempty"`
	// Device is what the request came through, DeviceUserID whom it belongs to.
	// The person signed in may be another one, or nobody on a public service.
	Device       string `json:"device,omitempty"`
	DeviceID     uint   `json:"device_id,omitempty"`
	DeviceUserID uint   `json:"device_user_id,omitempty"`
}

const (
	OutcomeProxied = "proxied"
	outcomeDenied  = "denied"

	ResultRefused = "refused"
	ResultSignIn  = "sign_in"
)

// Result tells visitors who were turned away from those who were only sent to
// the sign-in page. Everything else is the outcome.
func (e Entry) Result() string {
	switch {
	case e.Outcome != outcomeDenied:
		return e.Outcome
	case e.Reason == "login_required":
		return ResultSignIn
	default:
		return ResultRefused
	}
}

const (
	AddressesFull  = "full"
	AddressesShort = "short"
	AddressesNone  = "none"

	DefaultDays = 7
)

type Settings struct {
	Off       bool
	Days      int
	Addresses string
}

type Options struct {
	// Dir is the folder for the daily files. Without it, or when it cannot be
	// written, the last Capacity requests are kept in memory.
	Dir      string
	MaxBytes int64
	Capacity int

	// FilePath is one more plain file for other programs.
	FilePath     string
	MaxFileBytes int64
	MaxFiles     int

	// Settings is asked regularly, since another hub may have changed them.
	Settings func(context.Context) (Settings, error)
	// Observe sees every request before addresses are shortened, also while the
	// log is off. It runs on the way of the request and has to be fast.
	Observe func(Entry)
	Logger  *slog.Logger
}

const (
	queueSize         = 4096
	housekeepingEvery = time.Minute
	warnEvery         = time.Minute
)

type Recorder struct {
	opts     Options
	settings atomic.Pointer[Settings]
	memory   *memory
	files    *fileStore
	plain    *rotatingFile
	scans    chan struct{}
	exports  chan struct{}

	queue   chan Entry
	stop    chan struct{}
	running sync.WaitGroup
	dropped atomic.Uint64
	warned  time.Time
}

func New(opts Options) (*Recorder, error) {
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	r := &Recorder{opts: opts, scans: make(chan struct{}, 2), exports: make(chan struct{}, 2)}
	// Until the settings are known, nothing is stored that may be unwanted.
	r.settings.Store(&Settings{Off: opts.Settings != nil, Days: DefaultDays, Addresses: AddressesFull})
	if err := r.Reload(context.Background()); err != nil {
		opts.Logger.Warn("request log: reading the settings failed", "error", err)
	}
	if opts.Dir != "" {
		files, err := openFileStore(opts.Dir, opts.MaxBytes, opts.Logger)
		if err != nil {
			opts.Logger.Warn("request log: the folder cannot be used, keeping only the latest requests in memory", "error", err)
		}
		r.files = files
	}
	if r.files == nil {
		r.memory = newMemory(opts.Capacity)
	}
	if path := strings.TrimSpace(opts.FilePath); path != "" {
		file, err := openRotatingFile(path, opts.MaxFileBytes, opts.MaxFiles)
		if err != nil {
			return nil, err
		}
		r.plain = file
	}
	r.stop = make(chan struct{})
	if r.files != nil || r.plain != nil {
		r.queue = make(chan Entry, queueSize)
		r.running.Go(r.writeLoop)
	}
	if r.files != nil || opts.Settings != nil {
		r.running.Go(r.housekeeping)
	}
	return r, nil
}

// Reload applies the settings right away instead of within a minute.
func (r *Recorder) Reload(ctx context.Context) error {
	if r == nil || r.opts.Settings == nil {
		return nil
	}
	settings, err := r.opts.Settings(ctx)
	if err != nil {
		return err
	}
	if settings.Days <= 0 {
		settings.Days = DefaultDays
	}
	r.settings.Store(&settings)
	return nil
}

func (r *Recorder) Enabled() bool {
	return r != nil && !r.settings.Load().Off
}

// Record never waits for the disk. When that is too slow, requests are missing
// in the log.
func (r *Recorder) Record(entry Entry) {
	if r == nil {
		return
	}
	if r.opts.Observe != nil {
		r.opts.Observe(entry)
	}
	settings := r.settings.Load()
	if settings.Off {
		return
	}
	if r.memory != nil {
		r.memory.add(clean(entry, settings.Addresses))
	}
	if r.queue != nil {
		select {
		case r.queue <- entry:
		default:
			r.dropped.Add(1)
		}
	}
}

// Close writes what is waiting. Requests that finish later are not recorded.
func (r *Recorder) Close() {
	if r == nil {
		return
	}
	close(r.stop)
	r.running.Wait()
}

func (r *Recorder) writeLoop() {
	for {
		select {
		case entry := <-r.queue:
			r.write(entry)
		case <-r.stop:
			for len(r.queue) > 0 {
				r.write(<-r.queue)
			}
			if r.files != nil {
				r.files.close()
			}
			if r.plain != nil {
				_ = r.plain.Close()
			}
			return
		}
		if len(r.queue) == 0 && r.files != nil {
			r.warn(r.files.flush())
		}
	}
}

func (r *Recorder) write(entry Entry) {
	entry = clean(entry, r.settings.Load().Addresses)
	line, err := json.Marshal(entry)
	if err != nil {
		return
	}
	if r.files != nil {
		r.warn(r.files.append(entry, line))
	}
	if r.plain != nil {
		r.warn(r.plain.WriteLine(line))
	}
	if r.dropped.Load() > 0 && time.Since(r.warned) > warnEvery {
		r.warned = time.Now()
		r.opts.Logger.Warn("request log: the disk was too slow, some requests are missing", "count", r.dropped.Swap(0))
	}
}

func (r *Recorder) warn(err error) {
	if err != nil && time.Since(r.warned) > warnEvery {
		r.warned = time.Now()
		r.opts.Logger.Warn("request log: writing failed", "error", err)
	}
}

func (r *Recorder) housekeeping() {
	ticker := time.NewTicker(housekeepingEvery)
	defer ticker.Stop()
	for {
		if err := r.Reload(context.Background()); err != nil {
			r.opts.Logger.Warn("request log: reading the settings failed", "error", err)
		}
		if r.files != nil {
			if err := r.files.tidy(time.Now(), r.settings.Load().Days); err != nil {
				r.opts.Logger.Warn("request log: tidying up failed", "error", err)
			}
		}
		select {
		case <-r.stop:
			return
		case <-ticker.C:
		}
	}
}

// Tidy removes what is older than the settings allow without waiting for the
// next round.
func (r *Recorder) Tidy() error {
	if r == nil || r.files == nil {
		return nil
	}
	return r.files.tidy(time.Now(), r.settings.Load().Days)
}

// Usage is the space all files take, and when the oldest one begins.
func (r *Recorder) Usage() (bytes int64, since time.Time) {
	if r == nil || r.files == nil {
		return 0, time.Time{}
	}
	return r.files.usage()
}
