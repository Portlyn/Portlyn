package firststart

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"

	"portlyn/internal/backup"
	"portlyn/internal/config"
	"portlyn/internal/store"
)

var errForm = errors.New("the request needs a passphrase and then a file")

// handleRestore reads the form as a stream, a backup can be large.
func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) {
	if !s.begin(w, r) {
		return
	}
	defer s.mu.Unlock()
	form, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_form", errForm.Error())
		return
	}
	reader, err := openUpload(form)
	if err != nil {
		writeRestoreError(w, err)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	records, err := s.restore(ctx, reader)
	switch {
	case errors.Is(err, config.ErrKeysFixed):
		writeError(w, http.StatusConflict, "keys_fixed", err.Error())
		return
	case errors.Is(err, errBroken):
		s.internalError(w, err)
		return
	case err != nil:
		s.logger.Warn("the backup could not be restored", "error", err)
		writeRestoreError(w, err)
		return
	}
	s.record(r, "backup_restored", nil, map[string]any{"created": reader.Manifest.Created, "version": reader.Manifest.Version, "records": records})
	if empty, err := withoutAccount(ctx, s.db); err != nil {
		s.internalError(w, err)
		return
	} else if empty {
		writeError(w, http.StatusUnprocessableEntity, "no_account", "the backup has no account, start new instead")
		return
	}
	if err := s.keepHostOpen(ctx, r); err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"records": records})
	s.finish()
}

func openUpload(form *multipart.Reader) (*backup.Reader, error) {
	part, err := form.NextPart()
	if err != nil || part.FormName() != "passphrase" {
		return nil, errForm
	}
	passphrase, err := io.ReadAll(io.LimitReader(part, 4<<10))
	if err != nil {
		return nil, errForm
	}
	file, err := form.NextPart()
	if err != nil || file.FormName() != "file" {
		return nil, errForm
	}
	return backup.Open(file, string(passphrase))
}

var errBroken = errors.New("the restored hub cannot start")

// restore writes the keys before the data. Without data they belong to nothing,
// so a hub that stops in between is only empty again.
func (s *Server) restore(ctx context.Context, reader *backup.Reader) (int, error) {
	undo, err := config.UseRestoredKeys(reader.Manifest.Secrets)
	if err != nil {
		return 0, err
	}
	records, err := reader.Restore(ctx, s.db)
	if err != nil {
		if undone := undo(); undone != nil {
			return 0, errors.Join(errBroken, err, undone)
		}
	}
	// Taking keys back also takes them out of the environment.
	cfg, failed := config.LoadForStart()
	if failed != nil {
		return 0, errors.Join(errBroken, err, failed)
	}
	cfg.AppVersion = s.cfg.AppVersion
	s.cfg = cfg
	return records, err
}

// keepHostOpen lets the browser go on where it is. The address in the backup may
// still lead to another machine.
func (s *Server) keepHostOpen(ctx context.Context, r *http.Request) error {
	settings := store.NewAppSettingsStore(s.db)
	settings.SetDataEncryptionSecrets(s.cfg.DataEncryptionSecrets())
	if err := settings.SeedDefaults(ctx, s.cfg); err != nil {
		return err
	}
	item, err := settings.Get(ctx)
	if err != nil {
		return err
	}
	address := item.FrontendBaseURL
	if !s.cfg.FrontendBaseURLDefault {
		address = s.cfg.FrontendBaseURL
	}
	return settings.SetDashboardTemporaryHost(ctx, temporaryHost(address, r))
}

func writeRestoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errForm):
		writeError(w, http.StatusBadRequest, "invalid_form", err.Error())
	case errors.Is(err, backup.ErrPassphrase):
		writeError(w, http.StatusBadRequest, "wrong_passphrase", err.Error())
	case errors.Is(err, store.ErrNewerDump):
		writeError(w, http.StatusBadRequest, "newer_backup", store.ErrNewerDump.Error())
	case errors.Is(err, backup.ErrNoBackup), errors.Is(err, backup.ErrIncomplete):
		writeError(w, http.StatusBadRequest, "not_a_backup", err.Error())
	default:
		writeError(w, http.StatusBadRequest, "restore_failed", "the backup could not be restored")
	}
}
