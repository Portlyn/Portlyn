package http

import (
	stdhttp "net/http"
	"slices"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type createServiceKeyRequest struct {
	Name          string   `json:"name" validate:"required,max=200"`
	ExpiresInDays int      `json:"expires_in_days" validate:"omitempty,min=1,max=3650"`
	Paths         []string `json:"paths" validate:"max=50,dive,max=512"`
	Methods       []string `json:"methods" validate:"max=20,dive,alpha,max=20"`
	InAddress     bool     `json:"in_address"`
}

type serviceKeyResponse struct {
	domain.ServiceKey
	Status string `json:"status"`
}

type createServiceKeyResponse struct {
	serviceKeyResponse
	Key string `json:"key"`
}

func toServiceKeyResponse(item domain.ServiceKey) serviceKeyResponse {
	status := "active"
	if item.Expired(time.Now().UTC()) {
		status = "expired"
	}
	return serviceKeyResponse{ServiceKey: item, Status: status}
}

func (s *Server) serviceKeys() *store.ServiceKeyStore {
	return store.NewServiceKeyStore(s.db)
}

func (s *Server) handleListServiceKeys(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.loadService(w, r)
	if !ok {
		return
	}
	items, err := s.serviceKeys().ListByServiceID(r.Context(), service.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]serviceKeyResponse, 0, len(items))
	for _, item := range items {
		out = append(out, toServiceKeyResponse(item))
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) handleCreateServiceKey(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	service, ok := s.loadService(w, r)
	if !ok {
		return
	}
	if service.IsTerminal() {
		writeError(w, stdhttp.StatusBadRequest, "sign_in_required", "SSH and VNC services always need a sign-in")
		return
	}
	var req createServiceKeyRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item := &domain.ServiceKey{
		ServiceID:   service.ID,
		Name:        strings.TrimSpace(req.Name),
		Paths:       normalizeStringList(req.Paths),
		InAddress:   req.InAddress,
		CreatedByID: s.currentUserID(r),
	}
	if item.Name == "" {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "validation_error", "a key needs a name")
		return
	}
	// A path that is dropped would leave a key without any limit.
	if len(item.Paths) != len(req.Paths) || slices.ContainsFunc(item.Paths, unusableKeyPath) {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "invalid_path", "paths start with / and contain no spaces, ? or #")
		return
	}
	for _, method := range req.Methods {
		if method = strings.ToUpper(method); !slices.Contains(item.Methods, method) {
			item.Methods = append(item.Methods, method)
		}
	}
	if req.ExpiresInDays > 0 {
		expiresAt := time.Now().UTC().AddDate(0, 0, req.ExpiresInDays)
		item.ExpiresAt = &expiresAt
	}
	prefix, key, hash, err := auth.GenerateServiceKey()
	if err != nil {
		s.internalError(w, err)
		return
	}
	item.Prefix, item.KeyHash = prefix, hash
	if err := s.serviceKeys().Create(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	s.logServiceKey(r, "service_key_created", item)
	writeJSON(w, stdhttp.StatusCreated, createServiceKeyResponse{serviceKeyResponse: toServiceKeyResponse(*item), Key: key})
}

func unusableKeyPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.ContainsAny(path, " ?#\t") {
		return true
	}
	segments := strings.Split(path, "/")
	return slices.Contains(segments, "..") || slices.Contains(segments, ".")
}

func (s *Server) handleDeleteServiceKey(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	serviceID, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	id, ok := s.parseIDParam(w, r, "keyId")
	if !ok {
		return
	}
	item, err := s.serviceKeys().Delete(r.Context(), serviceID, id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	s.logServiceKey(r, "service_key_revoked", item)
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) logServiceKey(r *stdhttp.Request, action string, item *domain.ServiceKey) {
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "service", &item.ServiceID, map[string]any{
		"name": item.Name, "prefix": item.Prefix, "paths": item.Paths, "methods": item.Methods, "in_address": item.InAddress, "expires_at": item.ExpiresAt,
	})
}
