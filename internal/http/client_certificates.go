package http

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"mime"
	stdhttp "net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const (
	clientCertDefaultDays = 365
	clientCertFileTTL     = time.Hour
	clientCertAuthority   = "Portlyn"
)

type createClientCertificateRequest struct {
	Name          string `json:"name" validate:"required,max=64"`
	UserID        *uint  `json:"user_id"`
	ExpiresInDays int    `json:"expires_in_days" validate:"omitempty,min=1,max=3650"`
}

type clientCertificateResponse struct {
	domain.ClientCertificate
	Status        string `json:"status"`
	UserEmail     string `json:"user_email,omitempty"`
	AuthorityName string `json:"authority_name,omitempty"`
}

type createdClientCertificateResponse struct {
	clientCertificateResponse
	Password  string    `json:"password"`
	File      []byte    `json:"file"`
	FileURL   string    `json:"file_url"`
	FileUntil time.Time `json:"file_until"`
}

type createClientAuthorityRequest struct {
	CertificatePEM string `json:"certificate_pem" validate:"required"`
	PrivateKeyPEM  string `json:"private_key_pem"`
}

type clientAuthorityResponse struct {
	domain.ClientAuthority
	CanSign bool `json:"can_sign"`
}

func toClientCertificateResponse(item domain.ClientCertificate, now time.Time) clientCertificateResponse {
	status := "active"
	if item.RevokedAt != nil {
		status = "revoked"
	} else if !now.Before(item.ExpiresAt) {
		status = "expired"
	}
	return clientCertificateResponse{ClientCertificate: item, Status: status}
}

func (s *Server) handleListClientCertificates(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	ctx, now := r.Context(), time.Now()
	if err := s.clientCerts.DropOldFiles(ctx, now); err != nil {
		s.internalError(w, err)
		return
	}
	items, err := s.clientCerts.List(ctx)
	if err != nil {
		s.internalError(w, err)
		return
	}
	authorities, err := s.clientCerts.Authorities(ctx)
	if err != nil {
		s.internalError(w, err)
		return
	}
	users, err := s.users.List(ctx)
	if err != nil {
		s.internalError(w, err)
		return
	}
	authorityNames, emails := map[uint]string{}, map[uint]string{}
	for _, authority := range authorities {
		authorityNames[authority.ID] = authority.Name
	}
	for _, user := range users {
		emails[user.ID] = user.Email
	}
	out := make([]clientCertificateResponse, 0, len(items))
	for _, item := range items {
		response := toClientCertificateResponse(item, now)
		response.AuthorityName = authorityNames[item.AuthorityID]
		if item.UserID != nil {
			response.UserEmail = emails[*item.UserID]
		}
		out = append(out, response)
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) handleCreateClientCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createClientCertificateRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	ctx, now := r.Context(), time.Now().UTC()
	name := strings.TrimSpace(req.Name)
	if name == "" || strings.ContainsFunc(name, unicode.IsControl) {
		writeError(w, stdhttp.StatusBadRequest, "invalid_name", "a name is needed, without control characters")
		return
	}
	email := ""
	if req.UserID != nil {
		user, err := s.users.GetByID(ctx, *req.UserID)
		if err != nil {
			s.handleStoreError(w, err)
			return
		}
		email = user.Email
	}
	days := req.ExpiresInDays
	if days == 0 {
		days = clientCertDefaultDays
	}
	authority, key, err := s.signingClientAuthority(ctx, now)
	if err != nil {
		s.internalError(w, err)
		return
	}
	password := clientcert.NewPassword()
	item, file, err := clientcert.Issue(authority, key, name, password, now, now.AddDate(0, 0, days))
	if err != nil {
		s.internalError(w, err)
		return
	}
	token := rand.Text()
	until := now.Add(clientCertFileTTL)
	item.UserID, item.FileTokenHash, item.FileUntil = req.UserID, hashFileToken(token), &until
	if err := errors.Join(s.clientCerts.DropOldFiles(ctx, now), s.clientCerts.Create(ctx, item, base64.StdEncoding.EncodeToString(file))); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(ctx, r, s.currentUserID(r), "create", "client_certificate", &item.ID, map[string]any{"name": item.Name, "user": email, "expires_at": item.ExpiresAt})
	response := createdClientCertificateResponse{
		clientCertificateResponse: toClientCertificateResponse(*item, now),
		Password:                  password,
		File:                      file,
		FileURL:                   strings.TrimRight(s.cfg.FrontendBaseURL, "/") + "/api/v1/client-certificates/file?token=" + url.QueryEscape(token),
		FileUntil:                 until,
	}
	response.UserEmail, response.AuthorityName = email, authority.Name
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, stdhttp.StatusCreated, response)
}

// signingClientAuthority takes the newest authority with a key and makes one on
// first use.
func (s *Server) signingClientAuthority(ctx context.Context, now time.Time) (domain.ClientAuthority, string, error) {
	s.clientCerts.Signing.Lock()
	defer s.clientCerts.Signing.Unlock()
	authorities, err := s.clientCerts.Authorities(ctx)
	if err != nil {
		return domain.ClientAuthority{}, "", err
	}
	for _, authority := range authorities {
		if authority.KeyEncrypted == "" || !now.Before(authority.ExpiresAt) {
			continue
		}
		key, err := s.clientCerts.AuthorityKey(authority)
		if err != nil {
			s.logger.Warn("the key of a client certificate authority cannot be read", "authority_id", authority.ID, "error", err)
			continue
		}
		return authority, key, nil
	}
	authority, key, err := clientcert.NewAuthority(clientCertAuthority, now)
	if err != nil {
		return domain.ClientAuthority{}, "", err
	}
	return *authority, key, s.clientCerts.CreateAuthority(ctx, authority, key)
}

func hashFileToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// handleClientCertificateFile is for phones, nobody is signed in there. The file is
// locked with the password that only the admin saw.
func (s *Server) handleClientCertificateFile(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, encoded, err := s.clientCerts.File(r.Context(), hashFileToken(r.URL.Query().Get("token")), time.Now())
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, stdhttp.StatusNotFound, "not_found", "this link no longer works")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	file, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		s.internalError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-pkcs12")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.Name + ".p12"}))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(file)
}

func (s *Server) handleRevokeClientCertificate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.clientCerts.Revoke(r.Context(), id, time.Now()); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "revoke", "client_certificate", &id, map[string]any{})
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleListClientAuthorities(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.clientCerts.Authorities(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]clientAuthorityResponse, 0, len(items))
	for _, item := range items {
		out = append(out, clientAuthorityResponse{ClientAuthority: item, CanSign: item.KeyEncrypted != ""})
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) handleCreateClientAuthority(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createClientAuthorityRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item, err := clientcert.ParseAuthority(req.CertificatePEM, req.PrivateKeyPEM, time.Now())
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, "invalid_authority", err.Error())
		return
	}
	if err := s.clientCerts.CreateAuthority(r.Context(), item, strings.TrimSpace(req.PrivateKeyPEM)); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "create", "client_authority", &item.ID, map[string]any{"name": item.Name})
	writeJSON(w, stdhttp.StatusCreated, clientAuthorityResponse{ClientAuthority: *item, CanSign: item.KeyEncrypted != ""})
}

func (s *Server) handleDeleteClientAuthority(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.clientCerts.DeleteAuthority(r.Context(), id, time.Now()); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "client_authority", &id, map[string]any{})
	w.WriteHeader(stdhttp.StatusNoContent)
}
