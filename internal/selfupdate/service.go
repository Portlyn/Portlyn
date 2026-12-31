package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Service is a systemd unit whose program was replaced.
type Service struct {
	Unit string
	// Healthy asks the program itself. Without it a unit that keeps running
	// counts as healthy.
	Healthy func(ctx context.Context) error

	poll   time.Duration
	settle time.Duration
	limit  time.Duration
}

// ErrDidNotStart means that the new version crashed or never answered.
var ErrDidNotStart = errors.New("the new version did not start")

func (s Service) timing() (poll, settle, limit time.Duration) {
	poll, settle, limit = s.poll, s.settle, s.limit
	if poll == 0 {
		poll, settle, limit = time.Second, 10*time.Second, 5*time.Minute
	}
	return poll, settle, limit
}

// Restart starts the unit again and watches until the new version works.
func (s Service) Restart(ctx context.Context) error {
	if err := RestartSystemd(ctx, s.Unit); err != nil {
		return err
	}
	poll, settle, limit := s.timing()
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	restartsBefore := -1
	var goodSince time.Time
	for {
		state, err := s.Show(ctx, "ActiveState", "SubState", "NRestarts")
		if err == nil {
			restarts, _ := strconv.Atoi(state["NRestarts"])
			if restartsBefore < 0 {
				restartsBefore = restarts
			}
			if state["ActiveState"] == "failed" || restarts > restartsBefore {
				return ErrDidNotStart
			}
			good := state["ActiveState"] == "active" && state["SubState"] == "running" && (s.Healthy == nil || s.Healthy(ctx) == nil)
			switch {
			case !good:
				goodSince = time.Time{}
			case goodSince.IsZero():
				goodSince = time.Now()
			case time.Since(goodSince) >= settle:
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ErrDidNotStart
		case <-time.After(poll):
		}
	}
}

// Show reads properties of the unit.
func (s Service) Show(ctx context.Context, properties ...string) (map[string]string, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "show", "--property", strings.Join(properties, ","), s.Unit).Output()
	if err != nil {
		return nil, fmt.Errorf("systemctl show %s: %w", s.Unit, err)
	}
	values := map[string]string{}
	for line := range strings.Lines(string(out)) {
		if name, value, found := strings.Cut(strings.TrimSpace(line), "="); found {
			values[name] = value
		}
	}
	return values, nil
}

// EnvironmentFiles names the files the unit gets its settings from.
func (s Service) EnvironmentFiles(ctx context.Context) []string {
	properties, err := s.Show(ctx, "EnvironmentFiles", "WorkingDirectory")
	if err != nil {
		return nil
	}
	var files []string
	if path, _, _ := strings.Cut(properties["EnvironmentFiles"], " ("); path != "" {
		files = append(files, path)
	}
	if directory := strings.TrimPrefix(properties["WorkingDirectory"], "!"); directory != "" {
		if path := filepath.Join(directory, ".env"); len(files) == 0 || files[0] != path {
			files = append(files, path)
		}
	}
	return files
}

func (s Service) Stop(ctx context.Context) error {
	if out, err := exec.CommandContext(ctx, "systemctl", "stop", s.Unit).CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl stop %s: %w: %s", s.Unit, err, out)
	}
	return nil
}

// LastLog returns the last lines the unit wrote.
func (s Service) LastLog(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "journalctl", "--unit", s.Unit, "--lines", "15", "--no-pager", "--output", "cat").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// PutBack replaces the new program with the one that AtomicSwap kept.
func PutBack(currentPath, backupPath string, mode os.FileMode) error {
	if err := os.Chmod(backupPath, mode); err != nil {
		return err
	}
	return os.Rename(backupPath, currentPath)
}
