package geoip

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

const maxOwnFileBytes = 512 << 20

// ownFile remembers what was read last from the path in the settings.
type ownFile struct {
	path    string
	size    int64
	changed time.Time
	problem *Problem
}

// Refresh applies the settings and loads files that are already there. It
// never sends a request.
func (u *Updater) Refresh(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	u.mu.Lock()
	defer u.mu.Unlock()
	config, err := u.opts.Config(ctx)
	if err != nil {
		return err
	}
	before := u.config
	u.config = config
	if !config.automatic() {
		if u.cancel != nil {
			u.cancel()
		}
		u.running, u.forced = false, false
		u.problem, u.failures, u.checkedAt, u.nextCheck = nil, 0, time.Time{}, time.Time{}
	}
	if !config.Enabled {
		u.lookup.files.Store(nil)
		u.own = ownFile{}
		return nil
	}
	if config.automatic() && !before.automatic() {
		defer u.wakeUp()
	}
	for _, kind := range kinds {
		if problem := u.load(ctx, kind); problem != nil && u.problem == nil {
			u.problem = problem
		}
	}
	return nil
}

func (u *Updater) load(ctx context.Context, kind Kind) *Problem {
	if kind == Country && u.config.Path != "" {
		return u.loadOwnFile()
	}
	if sum, ok := u.config.Uploads[kind]; ok {
		return u.loadUpload(ctx, kind, sum)
	}
	if current := u.lookup.get(kind); current != nil && current.source != SourceOwnFile {
		return nil
	}
	stored, err := openFile(u.path(kind))
	if err != nil {
		u.lookup.set(kind, nil)
		if kind == Country && !u.config.automatic() {
			return &Problem{Code: ProblemMissing, err: errors.New("there is no file with countries")}
		}
		return nil
	}
	u.lookup.set(kind, stored)
	u.opts.Logger.Info("country database: loaded", "file", string(kind), "source", stored.source, "built_at", stored.builtAt)
	return nil
}

// loadOwnFile reads the file into memory. People replace it in place, and a
// file that shrinks while it is mapped would take the process down.
func (u *Updater) loadOwnFile() *Problem {
	next := ownFile{path: u.config.Path}
	if info, err := os.Stat(next.path); err == nil {
		next.size, next.changed = info.Size(), info.ModTime()
	}
	current := u.lookup.get(Country)
	loaded := current != nil && current.source == SourceOwnFile
	if next.path == u.own.path && next.size == u.own.size && next.changed.Equal(u.own.changed) && (loaded || u.own.problem != nil) {
		return u.own.problem
	}
	opened, err := readOwnFile(next.path)
	switch {
	case err == nil:
		u.lookup.set(Country, opened)
		u.opts.Logger.Info("country database: loaded", "path", next.path, "built_at", opened.builtAt)
	default:
		next.problem = &Problem{Code: ProblemOwnFile, err: err}
		u.opts.Logger.Warn("country database: own file cannot be used", "path", next.path, "error", err)
		if !loaded || next.path != u.own.path {
			u.lookup.set(Country, nil)
		}
	}
	u.own = next
	return next.problem
}

func readOwnFile(path string) (*file, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxOwnFileBytes {
		return nil, errors.New("not a file, or larger than 512 MB")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	reader, err := maxminddb.OpenBytes(content)
	if err != nil {
		return nil, err
	}
	if kind, ok := kindOf(reader); ok && kind != Country {
		return nil, errors.New("the file has no countries")
	}
	return newFile(reader, "", SourceOwnFile), nil
}

func (u *Updater) loadUpload(ctx context.Context, kind Kind, sum string) *Problem {
	if current := u.lookup.get(kind); current != nil && current.sha256 == sum && current.source == SourceUpload {
		return nil
	}
	if stored, err := openFile(u.path(kind)); err == nil && stored.sha256 == sum {
		stored.source = SourceUpload
		u.lookup.set(kind, stored)
		return nil
	}
	// Until the new file is there the old one stays in use, a busy database must
	// not close services.
	path, err := u.fetchUpload(ctx, kind, sum)
	if err != nil {
		u.opts.Logger.Warn("country database: upload cannot be used", "file", string(kind), "error", err)
		return asProblem(err, ProblemInvalid)
	}
	defer os.Remove(path)
	reader, err := maxminddb.Open(path)
	if err != nil {
		return &Problem{Code: ProblemInvalid, err: err}
	}
	if err := u.replace(kind, path, newFile(reader, sum, SourceUpload)); err != nil {
		return asProblem(err, ProblemDisk)
	}
	return nil
}

func (u *Updater) fetchUpload(ctx context.Context, kind Kind, sum string) (string, error) {
	packed, err := u.opts.Upload(ctx, kind)
	if err != nil {
		return "", err
	}
	content, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return "", err
	}
	path, got, err := u.write(content)
	if err != nil {
		return "", err
	}
	if got != sum {
		_ = os.Remove(path)
		return "", errors.New("the stored file is damaged")
	}
	return path, nil
}
