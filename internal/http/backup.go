package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"time"

	"portlyn/internal/backup"
)

const backupDownloadTimeout = time.Hour

type backupStatus struct {
	Enabled   bool          `json:"enabled"`
	Keep      int           `json:"keep"`
	Directory string        `json:"directory"`
	Failure   string        `json:"failure,omitempty"`
	Items     []backup.File `json:"items"`
}

// SetBackups connects the nightly copies.
func (s *Server) SetBackups(keeper *backup.Keeper) {
	s.backups = keeper
}

func (s *Server) handleListBackups(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	status := backupStatus{Items: []backup.File{}}
	if s.backups != nil {
		status.Enabled, status.Keep, status.Directory = s.backups.Enabled(), s.backups.Keep(), s.backups.Dir()
		status.Failure = s.backups.Failure()
		files, err := s.backups.List()
		if err != nil {
			status.Failure = err.Error()
		}
		status.Items = append(status.Items, files...)
	}
	writeJSON(w, stdhttp.StatusOK, status)
}

func (s *Server) handleDownloadBackup(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var request struct {
		Passphrase string `json:"passphrase" validate:"required,max=1024"`
	}
	if !s.decodeAndValidate(w, r, &request) {
		return
	}
	if len([]rune(request.Passphrase)) < backup.MinPassphrase {
		writeError(w, stdhttp.StatusBadRequest, "passphrase_too_short", backup.ErrTooShort.Error())
		return
	}
	if err := s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "backup_download", "system", nil, map[string]any{}); err != nil {
		s.internalError(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), backupDownloadTimeout)
	defer cancel()
	_ = stdhttp.NewResponseController(w).SetWriteDeadline(time.Now().Add(backupDownloadTimeout))

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="portlyn-%s.backup"`, time.Now().Format("20060102-150405")))
	w.Header().Set("Cache-Control", "no-store")
	if err := backup.Write(ctx, w, s.db, request.Passphrase, s.cfg.AppVersion, s.cfg.Secrets()); err != nil {
		if !errors.Is(err, context.Canceled) {
			s.logger.Error("backup download failed", "error", err)
		}
		panic(stdhttp.ErrAbortHandler)
	}
}
