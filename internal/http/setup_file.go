package http

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"time"

	"portlyn/internal/setup"
	"portlyn/internal/store"
)

type setupAttempt struct {
	sum    [sha256.Size]byte
	at     time.Time
	failed bool
}

func (s *Server) setupMarks() *store.SetupFileStore {
	return store.NewSetupFileStore(s.db)
}

// applySetupFile applies the file unless nothing changed since the last time.
// Failures are repeated, because the reason can be outside of the file.
func (s *Server) applySetupFile(ctx context.Context, path string, last *setupAttempt) *setupAttempt {
	name := filepath.Base(path)
	now := time.Now()
	file, err := setup.Load(path)
	if err == nil {
		err = file.Resolve()
	}
	if err != nil {
		err = &setupLoadError{withoutPath(err)}
	}
	attempt := &setupAttempt{at: now}
	if err == nil {
		// Includes the secrets, so that a new one is noticed as well.
		var content []byte
		content, err = json.Marshal(file)
		attempt.sum = sha256.Sum256(content)
	} else {
		attempt.sum = sha256.Sum256([]byte(err.Error()))
	}
	if last != nil && last.sum == attempt.sum {
		wait := setupFileAgain
		if last.failed {
			wait = setupFileRetry
		}
		if now.Sub(last.at) < wait {
			return last
		}
	}
	var result *SetupResult
	if err == nil {
		result, err = s.ApplySetup(ctx, file, SetupOptions{File: name})
	}
	attempt.failed = err != nil

	s.setup.mu.Lock()
	previous := s.setup.problem
	s.setup.file, s.setup.checked, s.setup.problem, s.setup.notes = name, now.UTC(), "", nil
	if err != nil {
		s.setup.problem = setupProblemText(err)
	} else {
		s.setup.notes = result.Notes
	}
	problem := s.setup.problem
	s.setup.mu.Unlock()

	switch {
	case problem != "" && problem != previous:
		s.logger.Error("setup file could not be applied", "file", name, "error", problem)
	case err == nil && len(result.Changes) > 0:
		s.logger.Info("applied setup file", "file", name, "changes", len(result.Changes))
	}
	return attempt
}

// setupProblemText keeps paths and errors of the database out of the dashboard.
func setupProblemText(err error) string {
	var problems *setupError
	if errors.As(err, &problems) {
		return problems.Error()
	}
	var load *setupLoadError
	if errors.As(err, &load) {
		return load.Error()
	}
	return errInternalSetup.Error()
}

func withoutPath(err error) error {
	if _, isPath := err.(*fs.PathError); !isPath {
		return err
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return errors.New("the file is missing")
	case errors.Is(err, fs.ErrPermission):
		return errors.New("the hub is not allowed to read the file")
	}
	return errors.New("the file could not be read")
}

type setupLoadError struct{ error }

func (e *setupLoadError) Unwrap() error { return e.error }

func (s *Server) setupConditions() []StatusCondition {
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if s.setup.problem == "" {
		return nil
	}
	return []StatusCondition{{
		Name: "setup_file", Scope: "cluster", Level: HealthLevelWarn, Reason: "setup_file_failed",
		Summary: s.setup.file + ": " + s.setup.problem, CheckedAt: s.setup.checked,
	}}
}

type setupStatus struct {
	File     string            `json:"file,omitempty"`
	Checked  *time.Time        `json:"checked_at,omitempty"`
	Problem  string            `json:"problem,omitempty"`
	Notes    []string          `json:"notes"`
	Entries  map[string][]uint `json:"entries"`
	Settings []string          `json:"settings"`
}

func (s *Server) readSetupStatus(ctx context.Context) (setupStatus, error) {
	marks, err := s.setupMarks().List(ctx)
	if err != nil {
		return setupStatus{}, err
	}
	out := setupStatus{Notes: []string{}, Entries: map[string][]uint{}, Settings: []string{}}
	for _, mark := range marks {
		out.File = mark.File
		if mark.Section == setup.Settings {
			out.Settings = append(out.Settings, mark.Key)
		} else {
			out.Entries[mark.Section] = append(out.Entries[mark.Section], mark.TargetID)
		}
	}
	s.setup.mu.Lock()
	defer s.setup.mu.Unlock()
	if s.setup.file != "" {
		checked := s.setup.checked
		out.File, out.Checked, out.Problem = s.setup.file, &checked, s.setup.problem
		out.Notes = append(out.Notes, s.setup.notes...)
	}
	return out, nil
}
