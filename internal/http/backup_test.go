package http

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/backup"
	"portlyn/internal/domain"
)

func TestDownloadBackup(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	token := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	request := func(passphrase string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/system/backup", strings.NewReader(`{"passphrase":"`+passphrase+`"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		return rec
	}
	if rec := request("short"); rec.Code != http.StatusBadRequest {
		t.Fatalf("short passphrase: %d", rec.Code)
	}
	rec := request("correct horse battery")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), ".backup") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	reader, err := backup.Open(bytes.NewReader(rec.Body.Bytes()), "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if reader.Manifest.Secrets["MFA_ENCRYPTION_SECRET"] != server.cfg.MFAEncryptionSecret {
		t.Fatalf("%+v", reader.Manifest)
	}
	target, cleanupTarget := newIntegrationServer(t)
	defer cleanupTarget()
	if _, err := reader.Restore(t.Context(), target.db); err != nil {
		t.Fatal(err)
	}
	var user domain.User
	if err := target.db.Where("email = ?", "admin@example.com").First(&user).Error; err != nil {
		t.Fatal(err)
	}
}
