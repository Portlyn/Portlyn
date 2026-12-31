package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	stdhttp "net/http"
	"regexp"
	"slices"
	"strconv"

	"portlyn/internal/domain"
	"portlyn/internal/setup"
)

func (s *Server) handleGetSetup(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	status, err := s.readSetupStatus(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, status)
}

func (s *Server) handleExportSetup(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var service uint64
	name := "portlyn.yaml"
	if raw := r.URL.Query().Get("service_id"); raw != "" {
		var err error
		if service, err = strconv.ParseUint(raw, 10, strconv.IntSize); err != nil || service == 0 {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", "service_id must be a positive integer")
			return
		}
		name = "service.yaml"
	}
	data, err := s.ExportSetup(r.Context(), uint(service))
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "export", "setup", nil, nil)
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

// handleApplySetup never looks up references to secrets. Otherwise everybody
// with an admin account could read the environment and the files of the hub.
func (s *Server) handleApplySetup(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	data, err := io.ReadAll(io.LimitReader(r.Body, setup.MaxBytes+1))
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "invalid_setup", "the file could not be read")
		return
	}
	file, err := setup.Parse(data)
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "invalid_setup", err.Error())
		return
	}
	result, err := s.ApplySetup(r.Context(), file, SetupOptions{DryRun: parseBoolQuery(r, "dry_run"), Prune: parseBoolQuery(r, "prune")})
	var problems *setupError
	if errors.As(err, &problems) {
		writeError(w, stdhttp.StatusBadRequest, "invalid_setup", problems.Error())
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, result)
}

var (
	lockedEntryPath    = regexp.MustCompile(`/api/v1/([a-z-]+)/(\d+)(?:/(?:members|services)(?:/(\d+))?)?$`)
	lockedSettingsPath = map[string]string{
		"/api/v1/settings/auth":    "",
		"/api/v1/settings/alerts":  "alert_",
		"/api/v1/settings/network": "",
		"/api/v1/tunnel/settings":  "tunnel_",
	}
)

// setupLockMiddleware keeps what comes from the setup file from being changed
// elsewhere, where the next start would undo it.
func (s *Server) setupLockMiddleware(next stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if r.Method != stdhttp.MethodGet && !s.setupAllows(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) setupAllows(w stdhttp.ResponseWriter, r *stdhttp.Request) bool {
	if prefix, ok := lockedSettingsPath[r.URL.Path]; ok {
		return s.setupAllowsSettings(w, r, prefix)
	}
	match := lockedEntryPath.FindStringSubmatch(r.URL.Path)
	if match == nil {
		return true
	}
	kind := slices.IndexFunc(setupKinds, func(kind setupKind) bool { return kind.api == match[1] })
	id, err := strconv.ParseUint(match[2], 10, strconv.IntSize)
	if kind < 0 || err != nil {
		return true
	}
	section := setupKinds[kind].section
	if section == setup.Users && r.Method == stdhttp.MethodPatch {
		// The file only has the first password, so a new one can be set here.
		fields, ok := peekFields(w, r)
		if user, err := s.users.GetByID(r.Context(), uint(id)); ok && err == nil && !isEmptyValue(fields["password"]) {
			delete(fields, "password")
			current := jsonMap(user)
			for name, value := range fields {
				ok = ok && sameValue(current[name], value)
			}
			if ok {
				return true
			}
		}
	}
	if s.refuseLocked(w, r, section, uint(id)) {
		return false
	}
	if section != setup.ServiceGroups {
		return true
	}
	return s.setupAllowsMembers(w, r, uint(id), match[3])
}

// setupAllowsMembers looks at the services, because they name their groups.
func (s *Server) setupAllowsMembers(w stdhttp.ResponseWriter, r *stdhttp.Request, group uint, service string) bool {
	var ids []uint
	if id, err := strconv.ParseUint(service, 10, strconv.IntSize); err == nil {
		ids = append(ids, uint(id))
	}
	if r.Method != stdhttp.MethodDelete {
		fields, _ := peekFields(w, r)
		if id, ok := fields["service_id"].(float64); ok {
			ids = append(ids, uint(id))
		}
		if wanted, ok := fields["service_ids"].([]any); ok {
			item, err := s.serviceGroups.GetByID(r.Context(), group)
			if err != nil {
				s.handleStoreError(w, err)
				return false
			}
			have := serviceIDsFromItems(item.Services)
			var after []uint
			for _, value := range wanted {
				if id, ok := value.(float64); ok {
					after = append(after, uint(id))
				}
			}
			for _, id := range slices.Concat(have, after) {
				if slices.Contains(have, id) != slices.Contains(after, id) {
					ids = append(ids, id)
				}
			}
		}
	}
	for _, id := range ids {
		if s.refuseLocked(w, r, setup.Services, id) {
			return false
		}
	}
	return true
}

func (s *Server) setupAllowsSettings(w stdhttp.ResponseWriter, r *stdhttp.Request, prefix string) bool {
	marks, err := s.setupMarks().List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return false
	}
	marks = slices.DeleteFunc(marks, func(mark domain.SetupFileEntry) bool { return mark.Section != setup.Settings })
	if len(marks) == 0 {
		return true
	}
	settings, err := s.appSettings.Get(r.Context())
	if err != nil {
		s.internalError(w, err)
		return false
	}
	current := settingsFields(settings)
	fields, _ := peekFields(w, r)
	for name, value := range fields {
		index := slices.IndexFunc(marks, func(mark domain.SetupFileEntry) bool { return mark.Key == prefix+name })
		if index >= 0 && value != nil && !sameValue(current[prefix+name], value) {
			writeSetupLock(w, name+" comes", marks[index].File)
			return false
		}
	}
	return true
}

// refuseLocked answers the request when the entry comes from the setup file.
func (s *Server) refuseLocked(w stdhttp.ResponseWriter, r *stdhttp.Request, section string, id uint) bool {
	file, err := s.setupMarks().Find(r.Context(), section, id)
	if err != nil {
		s.internalError(w, err)
		return true
	}
	if file == "" {
		return false
	}
	writeSetupLock(w, "this comes", file)
	return true
}

func writeSetupLock(w stdhttp.ResponseWriter, what, file string) {
	writeError(w, stdhttp.StatusConflict, "comes_from_file", fmt.Sprintf("%s from %s, change it there", what, file))
}

// peekFields reads the body and puts it back for the handler.
func peekFields(w stdhttp.ResponseWriter, r *stdhttp.Request) (map[string]any, bool) {
	data, err := io.ReadAll(stdhttp.MaxBytesReader(w, r.Body, 4<<20))
	r.Body = io.NopCloser(bytes.NewReader(data))
	if err != nil {
		return nil, false
	}
	var fields map[string]any
	return fields, json.Unmarshal(data, &fields) == nil
}
