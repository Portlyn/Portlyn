package backup

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
)

const (
	extension   = ".backup"
	nightly     = "portlyn-"
	stamp       = "20060102-150405"
	nightlyHour = 3
	firstLook   = 5 * time.Minute
	lookEvery   = 10 * time.Minute
	copyTimeout = time.Hour
)

// File is a copy in the backup directory.
type File struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	Created time.Time `json:"created"`
}

type KeeperOptions struct {
	DB         *gorm.DB
	Dir        string
	Keep       int
	Passphrase string
	Version    string
	Secrets    map[string]string
	Logger     *slog.Logger
}

// Keeper writes a copy every night and removes the oldest ones.
type Keeper struct {
	options KeeperOptions
	writing sync.Mutex

	mu      sync.Mutex
	failure string
}

func NewKeeper(options KeeperOptions) *Keeper {
	if absolute, err := filepath.Abs(options.Dir); err == nil {
		options.Dir = absolute
	}
	return &Keeper{options: options}
}

// Enabled reports whether copies are made every night.
func (k *Keeper) Enabled() bool { return k.options.Keep > 0 }

func (k *Keeper) Dir() string { return k.options.Dir }

func (k *Keeper) Keep() int { return k.options.Keep }

// Failure says why the last copy could not be made.
func (k *Keeper) Failure() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.failure
}

func (k *Keeper) Start(ctx context.Context) {
	if !k.Enabled() {
		return
	}
	go func() {
		timer := time.NewTimer(firstLook)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
			k.look(ctx, time.Now())
			timer.Reset(lookEvery)
		}
	}()
}

func (k *Keeper) look(ctx context.Context, now time.Time) {
	files, err := k.List()
	if err == nil && len(files) > 0 && !files[0].Created.Before(lastNight(now)) {
		return
	}
	file, err := k.Make(ctx, now)
	k.mu.Lock()
	known := k.failure
	k.failure = ""
	if err != nil {
		k.failure = err.Error()
	}
	k.mu.Unlock()
	switch {
	case err == nil:
		k.options.Logger.Info("backup written", "file", file.Name, "bytes", file.Size)
	case ctx.Err() == nil && known != err.Error():
		k.options.Logger.Error("backup failed", "directory", k.options.Dir, "error", err)
	}
}

func lastNight(now time.Time) time.Time {
	due := time.Date(now.Year(), now.Month(), now.Day(), nightlyHour, 0, 0, 0, now.Location())
	if due.After(now) {
		due = due.AddDate(0, 0, -1)
	}
	return due
}

// Make writes a copy now and removes what is too old.
func (k *Keeper) Make(ctx context.Context, now time.Time) (File, error) {
	k.writing.Lock()
	defer k.writing.Unlock()
	ctx, cancel := context.WithTimeout(ctx, copyTimeout)
	defer cancel()

	name := nightly + now.UTC().Format(stamp) + extension
	path := filepath.Join(k.options.Dir, name)
	if err := WriteFile(ctx, path, k.options.DB, k.options.Passphrase, k.options.Version, k.options.Secrets); err != nil {
		return File{}, err
	}
	files, err := k.List()
	if err != nil {
		return File{}, err
	}
	for i, file := range files {
		if i >= max(k.options.Keep, 1) {
			_ = os.Remove(filepath.Join(k.options.Dir, file.Name))
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return File{}, err
	}
	return File{Name: name, Size: info.Size(), Created: now.UTC().Truncate(time.Second)}, nil
}

// List returns the nightly copies, newest first.
func (k *Keeper) List() ([]File, error) {
	entries, err := os.ReadDir(k.options.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files := make([]File, 0, len(entries))
	for _, entry := range entries {
		created, ok := createdAt(entry.Name())
		if !ok {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, File{Name: entry.Name(), Size: info.Size(), Created: created})
	}
	slices.SortFunc(files, func(a, b File) int { return b.Created.Compare(a.Created) })
	return files, nil
}

func createdAt(name string) (time.Time, bool) {
	middle, ok := strings.CutPrefix(name, nightly)
	if !ok {
		return time.Time{}, false
	}
	middle, ok = strings.CutSuffix(middle, extension)
	if !ok {
		return time.Time{}, false
	}
	created, err := time.Parse(stamp, middle)
	return created, err == nil
}

// WriteFile writes a backup that only the owner can read. The file appears when
// it is complete.
func WriteFile(ctx context.Context, path string, db *gorm.DB, passphrase, version string, secrets map[string]string) (err error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = file.Close()
			_ = os.Remove(file.Name())
		}
	}()
	if err := Write(ctx, file, db, passphrase, version, secrets); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
