package firststart

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/auth"
	"portlyn/internal/backup"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const passphrase = "correct horse battery"

// emptyHub is a hub that was started without a single variable.
func emptyHub(t *testing.T) (config.Config, *gorm.DB) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for _, name := range append(config.KeyNames(), "DATA_ENCRYPTION_LEGACY_SECRETS", "DATABASE_URL", "DATABASE_DRIVER", "CERTIFICATE_STORAGE_DIR", "ALLOW_INSECURE_DEV_MODE", "FRONTEND_BASE_URL", "ADMIN_EMAIL", "ADMIN_PASSWORD", "OIDC_ENABLED") {
		t.Setenv(name, "")
	}
	t.Setenv("DATABASE_PATH", filepath.Join(dir, "portlyn.db"))
	cfg, err := config.LoadForStart()
	if err != nil {
		t.Fatal(err)
	}
	return cfg, migrated(t, cfg)
}

func migrated(t *testing.T, cfg config.Config) *gorm.DB {
	t.Helper()
	db, err := store.NewDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func newSetup(t *testing.T, cfg config.Config, db *gorm.DB) (*Server, string) {
	t.Helper()
	pages := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "page "+r.URL.Path) })
	return New(Options{Config: cfg, DB: db, Pages: pages, Logger: slog.New(slog.DiscardHandler)})
}

func send(server *Server, method, target, code, contentType string, body io.Reader) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, target, body)
	request.Header.Set(codeHeader, code)
	request.Header.Set("Content-Type", contentType)
	answer := httptest.NewRecorder()
	server.Handler().ServeHTTP(answer, request)
	return answer
}

func start(server *Server, target, code, body string) *httptest.ResponseRecorder {
	return send(server, http.MethodPost, target, code, "application/json", strings.NewReader(body))
}

func accounts(t *testing.T, db *gorm.DB) []domain.User {
	t.Helper()
	users, err := store.NewUserStore(db).List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return users
}

func TestNeeded(t *testing.T) {
	cfg, db := emptyHub(t)
	needed := func(change func(*config.Config)) bool {
		changed := cfg
		change(&changed)
		answer, err := Needed(t.Context(), changed, db)
		if err != nil {
			t.Fatal(err)
		}
		return answer
	}
	if !needed(func(*config.Config) {}) {
		t.Error("a hub without an account needs the setup")
	}
	if !needed(func(c *config.Config) { c.AdminEmail = "admin@example.com" }) {
		t.Error("an email without a password makes no account")
	}
	if needed(func(c *config.Config) { c.AdminEmail, c.AdminPassword = "admin@example.com", "a long password" }) {
		t.Error("ADMIN_EMAIL already makes the account")
	}
	if needed(func(c *config.Config) { c.OIDC.Enabled = true }) {
		t.Error("the first account comes from single sign-on")
	}
	if err := store.NewUserStore(db).Create(t.Context(), &domain.User{Email: "a@example.com", Role: domain.RoleAdmin, Active: true}); err != nil {
		t.Fatal(err)
	}
	if needed(func(*config.Config) {}) {
		t.Error("there is an account")
	}
}

func TestOnlyTheSetupIsServed(t *testing.T) {
	cfg, db := emptyHub(t)
	server, _ := newSetup(t, cfg, db)
	for target, want := range map[string]int{
		"http://203.0.113.9/":                         http.StatusFound,
		"http://app.example.com/login/":               http.StatusFound,
		"http://app.example.com/index.html":           http.StatusFound,
		"http://app.example.com/login/__next.png":     http.StatusFound,
		"http://203.0.113.9/setup/?code=x":            http.StatusOK,
		"http://203.0.113.9/_next/static/a.js":        http.StatusOK,
		"http://203.0.113.9/logo.svg":                 http.StatusOK,
		"http://203.0.113.9/livez":                    http.StatusOK,
		"http://203.0.113.9/readyz":                   http.StatusOK,
		"http://203.0.113.9/api/v1/auth/config":       http.StatusForbidden,
		"http://203.0.113.9/api/v1/setup":             http.StatusForbidden,
		"http://203.0.113.9/api/v1/setup/restore":     http.StatusForbidden,
		"http://203.0.113.9/api/v1/nodes/enroll":      http.StatusForbidden,
		"http://203.0.113.9/install.sh":               http.StatusFound,
		"http://203.0.113.9/_portlyn/session-bridge":  http.StatusFound,
		"http://203.0.113.9/setup/../api/v1/services": http.StatusOK,
	} {
		answer := send(server, http.MethodGet, target, "", "", nil)
		if answer.Code != want {
			t.Errorf("%s: %d, want %d", target, answer.Code, want)
		}
		if want == http.StatusFound && answer.Header().Get("Location") != "/setup/" {
			t.Errorf("%s leads to %q", target, answer.Header().Get("Location"))
		}
	}
	if answer := send(server, http.MethodGet, "/setup/?code=x", "", "", nil); answer.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Error("the code can leave with the referrer")
	}
}

func TestTheCodeIsRequired(t *testing.T) {
	cfg, db := emptyHub(t)
	server, code := newSetup(t, cfg, db)
	body := `{"address":"portlyn.example.com","email":"admin@example.com","password":"StrongPass123!"}`
	for range codeAttempts {
		if answer := start(server, "http://203.0.113.9/api/v1/setup", "WRONG", body); answer.Code != http.StatusForbidden {
			t.Fatalf("got %d", answer.Code)
		}
	}
	if answer := start(server, "http://203.0.113.9/api/v1/setup", code, body); answer.Code != http.StatusTooManyRequests {
		t.Fatalf("no limit: %d", answer.Code)
	}
	if len(accounts(t, db)) != 0 {
		t.Fatal("an account without the code")
	}
	other, otherCode := newSetup(t, cfg, db)
	if otherCode == code || len(code) < 26 {
		t.Fatalf("weak code %q", code)
	}
	for range 3 * codeAttempts {
		if answer := send(other, http.MethodGet, "http://203.0.113.9/api/v1/setup", strings.ToLower(otherCode), "", nil); answer.Code != http.StatusOK {
			t.Fatalf("the right code counts as an attempt: %d", answer.Code)
		}
	}
}

func TestStartNew(t *testing.T) {
	cfg, db := emptyHub(t)
	server, code := newSetup(t, cfg, db)
	const target = "http://203.0.113.9:8080/api/v1/setup"
	for _, body := range []string{
		`{"address":"portlyn.example.com","email":"nobody","password":"StrongPass123!"}`,
		`{"address":"portlyn.example.com","email":"admin@example.com","password":"short"}`,
		`{"address":"not a name","email":"admin@example.com","password":"StrongPass123!"}`,
		`{"address":"portlyn.example.com","email":"admin@example.com","password":"` + strings.Repeat("a", 73) + `"}`,
	} {
		if answer := start(server, target, code, body); answer.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, answer.Code)
		}
	}
	good := `{"address":"portlyn.example.com","email":" Admin@Example.com ","password":"StrongPass123!"}`
	if answer := start(server, target, code, good); answer.Code != http.StatusCreated {
		t.Fatalf("%d %s", answer.Code, answer.Body)
	}
	users := accounts(t, db)
	if len(users) != 1 || users[0].Email != "admin@example.com" || users[0].Role != domain.RoleAdmin || users[0].MustChangePassword || auth.CheckPassword(users[0].PasswordHash, "StrongPass123!") != nil {
		t.Fatalf("%+v", users)
	}
	settings, err := store.NewAppSettingsStore(db).Get(t.Context())
	if err != nil || settings.FrontendBaseURL != "https://portlyn.example.com" || settings.DashboardTemporaryHost != "203.0.113.9" {
		t.Fatalf("%q %q %v", settings.FrontendBaseURL, settings.DashboardTemporaryHost, err)
	}
	entries, _, err := store.NewAuditStore(db, []byte(cfg.AuditHMACSecret)).List(t.Context(), store.AuditListParams{Limit: 10})
	if err != nil || len(entries) != 1 || entries[0].Action != "setup_completed" || strings.Contains(entries[0].Details, "StrongPass") {
		t.Fatalf("%+v %v", entries, err)
	}
	if answer := start(server, target, code, good); answer.Code != http.StatusConflict {
		t.Fatalf("the code still works: %d", answer.Code)
	}
}

func TestAddress(t *testing.T) {
	for _, item := range []struct{ typed, host, origin, want string }{
		{"portlyn.example.com", "203.0.113.9", "", "https://portlyn.example.com"},
		{"https://Portlyn.example.com/", "203.0.113.9", "", "https://portlyn.example.com"},
		{"portlyn.example.com:8443", "203.0.113.9", "", "https://portlyn.example.com:8443"},
		{"192.168.1.20", "192.168.1.20", "", "http://192.168.1.20"},
		{"192.168.1.20:8000", "192.168.1.20:8000", "", "http://192.168.1.20:8000"},
		{"192.168.1.20", "192.168.1.20:8000", "", "http://192.168.1.20:8000"},
		{"[2001:db8::1]", "[2001:db8::1]", "", "http://[2001:db8::1]"},
		{"nas.example.com", "nas.example.com", "https://nas.example.com", "https://nas.example.com"},
		{"nas.example.com", "nas.example.com", "https://other.example.com", "http://nas.example.com"},
		{"https://nas.lan", "nas.lan", "", "https://nas.lan"},
		{"http://portlyn.example.com", "203.0.113.9", "", ""},
		{"ftp://portlyn.example.com", "203.0.113.9", "", ""},
		{"https://user@portlyn.example.com", "203.0.113.9", "", ""},
		{"portlyn.example.com/path", "203.0.113.9", "", ""},
		{"portlyn.example.com?x=1", "203.0.113.9", "", ""},
		{"*.example.com", "203.0.113.9", "", ""},
		{"", "203.0.113.9", "", ""},
	} {
		request := httptest.NewRequest(http.MethodPost, "/", nil)
		request.Host = item.host
		request.Header.Set("Origin", item.origin)
		got, err := dashboardAddress(item.typed, request)
		if got != item.want || (err == nil) != (item.want != "") {
			t.Errorf("%q on %s: %q %v, want %q", item.typed, item.host, got, err, item.want)
		}
	}
}

// oldHub returns a backup of a hub with other keys.
func oldHub(t *testing.T, withAccount bool) ([]byte, map[string]string) {
	t.Helper()
	db := migrated(t, config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "old.db")})
	keys := map[string]string{}
	for _, name := range config.KeyNames() {
		keys[name] = strings.ToLower(name) + "-of-the-old-hub-0123456789abcdef"
	}
	cfg := config.Config{FrontendBaseURL: "https://portlyn.example.com", DataEncryptionSecret: keys["DATA_ENCRYPTION_SECRET"]}
	cfg.OIDC.ClientSecret = "single sign-on secret"
	if err := store.NewAppSettingsStore(db).SeedDefaults(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if withAccount {
		if err := store.NewUserStore(db).Create(t.Context(), &domain.User{Email: "old@example.com", Role: domain.RoleAdmin, Active: true}); err != nil {
			t.Fatal(err)
		}
	}
	var file bytes.Buffer
	if err := backup.Write(t.Context(), &file, db, passphrase, "v1.7.1", keys); err != nil {
		t.Fatal(err)
	}
	return file.Bytes(), keys
}

func restore(t *testing.T, server *Server, code, phrase string, file []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("passphrase", phrase); err != nil {
		t.Fatal(err)
	}
	part, err := form.CreateFormFile("file", "hub.backup")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(file)
	_ = form.Close()
	return send(server, http.MethodPost, "http://203.0.113.9/api/v1/setup/restore", code, form.FormDataContentType(), &body)
}

func TestRestore(t *testing.T) {
	file, keys := oldHub(t, true)
	cfg, db := emptyHub(t)
	server, code := newSetup(t, cfg, db)

	before, err := os.ReadFile(config.KeysPath())
	if err != nil {
		t.Fatal(err)
	}
	for name, attempt := range map[string]*httptest.ResponseRecorder{
		"wrong_passphrase": restore(t, server, code, "something else", file),
		"not_a_backup":     restore(t, server, code, passphrase, []byte("a photo")),
	} {
		if attempt.Code != http.StatusBadRequest || !strings.Contains(attempt.Body.String(), name) {
			t.Errorf("%s: %d %s", name, attempt.Code, attempt.Body)
		}
	}
	if answer := restore(t, server, code, passphrase, file[:len(file)-40]); answer.Code < 400 {
		t.Errorf("half a file: %d", answer.Code)
	}
	if after, _ := os.ReadFile(config.KeysPath()); !bytes.Equal(before, after) || len(accounts(t, db)) != 0 {
		t.Fatal("a failed attempt changed something")
	}
	if server.cfg.DataEncryptionSecret != cfg.DataEncryptionSecret {
		t.Fatal("a failed attempt changed the keys in use")
	}

	if answer := restore(t, server, code, passphrase, file); answer.Code != http.StatusOK {
		t.Fatalf("%d %s", answer.Code, answer.Body)
	}
	if server.cfg.DataEncryptionSecret != keys["DATA_ENCRYPTION_SECRET"] || server.cfg.AuditHMACSecret != keys["AUDIT_HMAC_SECRET"] {
		t.Fatal("the hub goes on with its own keys")
	}
	for _, name := range config.KeyNames() {
		t.Setenv(name, "")
	}
	restarted, err := config.LoadForStart()
	if err != nil || restarted.DataEncryptionSecret != keys["DATA_ENCRYPTION_SECRET"] {
		t.Fatalf("a restart loses the keys: %v", err)
	}
	if users := accounts(t, db); len(users) != 1 || users[0].Email != "old@example.com" {
		t.Fatalf("%+v", users)
	}
	settings := store.NewAppSettingsStore(db)
	settings.SetDataEncryptionSecrets(restarted.DataEncryptionSecrets())
	item, err := settings.Get(t.Context())
	if err != nil || item.OIDCClientSecret != "single sign-on secret" || item.DashboardTemporaryHost != "203.0.113.9" {
		t.Fatalf("%+v %v", item, err)
	}
}

func TestRestoreBringsTheSignInProviders(t *testing.T) {
	for name, older := range map[string]bool{"this version": false, "a version with a single provider": true} {
		t.Run(name, func(t *testing.T) {
			db := migrated(t, config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "old.db")})
			keys := map[string]string{}
			for _, name := range config.KeyNames() {
				keys[name] = strings.ToLower(name) + "-of-the-old-hub-0123456789abcdef"
			}
			old := config.Config{FrontendBaseURL: "https://portlyn.example.com", DataEncryptionSecret: keys["DATA_ENCRYPTION_SECRET"]}
			old.OIDC = config.OIDCConfig{Enabled: true, IssuerURL: "https://id.example.com", ClientID: "portlyn", ClientSecret: "single sign-on secret"}
			if err := store.NewAppSettingsStore(db).SeedDefaults(t.Context(), old); err != nil {
				t.Fatal(err)
			}
			admin := &domain.User{Email: "old@example.com", Role: domain.RoleAdmin, Active: true, AuthProvider: domain.AuthProviderOIDC, AuthProviderRef: "subject"}
			if err := store.NewUserStore(db).Create(t.Context(), admin); err != nil {
				t.Fatal(err)
			}
			if older {
				for _, statement := range []string{"DELETE FROM sign_in_providers", "DELETE FROM schema_migrations WHERE id >= '0013'"} {
					if err := db.Exec(statement).Error; err != nil {
						t.Fatal(err)
					}
				}
			} else if err := store.NewSignInProviderStore(db, nil).Connect(t.Context(), &domain.UserIdentity{UserID: admin.ID, ProviderID: 1, Subject: "subject"}); err != nil {
				t.Fatal(err)
			}
			var file bytes.Buffer
			if err := backup.Write(t.Context(), &file, db, passphrase, "v1.7.1", keys); err != nil {
				t.Fatal(err)
			}

			cfg, empty := emptyHub(t)
			server, code := newSetup(t, cfg, empty)
			if answer := restore(t, server, code, passphrase, file.Bytes()); answer.Code != http.StatusOK {
				t.Fatalf("%d %s", answer.Code, answer.Body)
			}
			providers := store.NewSignInProviderStore(empty, server.cfg.DataEncryptionSecrets())
			items, err := providers.List(t.Context())
			if err != nil || len(items) != 1 || !items[0].Enabled || items[0].IssuerURL != "https://id.example.com" || items[0].ClientSecret != "single sign-on secret" {
				t.Fatalf("%+v %v", items, err)
			}
			if identity, err := providers.IdentityBySubject(t.Context(), items[0].ID, "subject"); err != nil || identity.UserID != admin.ID {
				t.Fatalf("%+v %v", identity, err)
			}
		})
	}
}

func TestRestoreRefusesWhatCannotWork(t *testing.T) {
	t.Run("keys from variables", func(t *testing.T) {
		file, _ := oldHub(t, true)
		cfg, db := emptyHub(t)
		t.Setenv("JWT_SECRET", "set-by-hand-0123456789abcdef0123456789")
		server, code := newSetup(t, cfg, db)
		if answer := restore(t, server, code, passphrase, file); answer.Code != http.StatusConflict || len(accounts(t, db)) != 0 {
			t.Fatalf("%d %s", answer.Code, answer.Body)
		}
	})
	t.Run("no account in the backup", func(t *testing.T) {
		file, _ := oldHub(t, false)
		cfg, db := emptyHub(t)
		server, code := newSetup(t, cfg, db)
		if answer := restore(t, server, code, passphrase, file); answer.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%d %s", answer.Code, answer.Body)
		}
		body := `{"address":"203.0.113.9","email":"admin@example.com","password":"StrongPass123!"}`
		if answer := start(server, "http://203.0.113.9/api/v1/setup", code, body); answer.Code != http.StatusCreated {
			t.Fatalf("%d %s", answer.Code, answer.Body)
		}
	})
}

func TestAnotherHubWasFaster(t *testing.T) {
	file, _ := oldHub(t, true)
	cfg, db := emptyHub(t)
	server, code := newSetup(t, cfg, db)
	if err := store.NewUserStore(db).Create(t.Context(), &domain.User{Email: "first@example.com", Role: domain.RoleAdmin, Active: true}); err != nil {
		t.Fatal(err)
	}
	body := `{"address":"203.0.113.9","email":"second@example.com","password":"StrongPass123!"}`
	for name, answer := range map[string]*httptest.ResponseRecorder{
		"start":   start(server, "http://203.0.113.9/api/v1/setup", code, body),
		"restore": restore(t, server, code, passphrase, file),
	} {
		if answer.Code != http.StatusConflict {
			t.Errorf("%s: %d %s", name, answer.Code, answer.Body)
		}
	}
	if users := accounts(t, db); len(users) != 1 || users[0].Email != "first@example.com" {
		t.Fatalf("%+v", users)
	}
	select {
	case <-server.done:
	default:
		t.Fatal("the hub does not go on")
	}
}

func TestStatusAnswersDuringARestore(t *testing.T) {
	cfg, db := emptyHub(t)
	server, code := newSetup(t, cfg, db)
	server.mu.Lock()
	defer server.mu.Unlock()
	answered := make(chan int, 1)
	go func() { answered <- send(server, http.MethodGet, "/api/v1/setup", code, "", nil).Code }()
	select {
	case status := <-answered:
		if status != http.StatusOK {
			t.Fatalf("got %d", status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the page hangs until the restore ends")
	}
}

func TestRunEndsWithTheSetup(t *testing.T) {
	cfg, db := emptyHub(t)
	cfg.HTTPAddr, cfg.ProxyHTTPAddr = "127.0.0.1:0", "127.0.0.1:0"
	server, code := newSetup(t, cfg, db)
	ended := make(chan error, 1)
	go func() {
		_, err := server.Run(context.Background())
		ended <- err
	}()
	body := `{"address":"localhost","email":"admin@example.com","password":"StrongPass123!"}`
	if answer := start(server, "http://localhost/api/v1/setup", code, body); answer.Code != http.StatusCreated {
		t.Fatalf("%d %s", answer.Code, answer.Body)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting")
	}
}

func TestPrintLink(t *testing.T) {
	for _, item := range []struct {
		host, listen, link string
		hint               bool
	}{
		{"203.0.113.9", ":80", "http://203.0.113.9/setup?code=ABC\n", false},
		{"192.168.1.20", ":8000", "http://192.168.1.20:8000/setup?code=ABC\n", true},
		{"localhost", ":80", "http://localhost/setup?code=ABC\n", true},
		{"2001:db8::1", ":80", "http://[2001:db8::1]/setup?code=ABC\n", false},
	} {
		var out bytes.Buffer
		printLink(&out, item.host, item.listen, "ABC")
		if !strings.Contains(out.String(), item.link) || strings.Contains(out.String(), "in place of") != item.hint {
			t.Errorf("%s", out.String())
		}
	}
}
