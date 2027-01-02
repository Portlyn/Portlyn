package http

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

// mailbox is an email server that keeps what it gets, after the recipient.
func mailbox(t *testing.T) (int, <-chan string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	mails := make(chan string, 4)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, "220 test\r\n")
			lines, recipient := bufio.NewScanner(conn), ""
			for lines.Scan() {
				answer := "250 ok"
				if to, found := strings.CutPrefix(lines.Text(), "RCPT TO:"); found {
					recipient = to
				}
				switch strings.ToUpper(lines.Text()) {
				case "DATA":
					_, _ = io.WriteString(conn, "354 go\r\n")
					var mail strings.Builder
					fmt.Fprintln(&mail, recipient)
					for lines.Scan() && lines.Text() != "." {
						fmt.Fprintln(&mail, lines.Text())
					}
					mails <- mail.String()
				case "QUIT":
					answer = "221 bye"
				}
				_, _ = io.WriteString(conn, answer+"\r\n")
			}
			_ = conn.Close()
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, mails
}

func TestCodesArriveInTheLanguageOfTheAccount(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	port, mails := mailbox(t)
	settings, err := server.appSettings.Get(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	settings.OTPEnabled = true
	settings.SMTPEnabled, settings.SMTPHost, settings.SMTPPort, settings.SMTPFromEmail, settings.SMTPEncryption = true, "127.0.0.1", port, "hub@example.com", "none"
	if err := server.appSettings.Upsert(t.Context(), settings); err != nil {
		t.Fatal(err)
	}
	user, login := addUser(t, server, "lena@example.com", domain.RoleViewer)
	ask := func() string {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/request-otp", strings.NewReader(`{"email":"lena@example.com"}`))
		csrf := mustIssueCSRFToken(t, server)
		req.Header.Set("X-CSRF-Token", csrf)
		req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept-Language", "fr")
		rec := httptest.NewRecorder()
		server.Router().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		select {
		case mail := <-mails:
			return mail
		case <-time.After(5 * time.Second):
			t.Fatal("no email arrived")
			return ""
		}
	}
	if mail := ask(); !strings.Contains(mail, "Votre code de connexion") {
		t.Fatalf("not in the language of the page: %s", mail)
	}
	if rec := callAPI(t, server, http.MethodPut, "/api/v1/me/language", `{"language":"xx"}`, login.Token); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown language: %d", rec.Code)
	}
	if rec := callAPI(t, server, http.MethodPut, "/api/v1/me/language", `{"language":"de"}`, login.Token); rec.Code != http.StatusNoContent {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if fresh, err := server.users.GetByID(t.Context(), user.ID); err != nil || fresh.Language != "de" {
		t.Fatalf("%+v %v", fresh, err)
	}
	if rec := callAPI(t, server, http.MethodGet, "/api/v1/me", "", login.Token); !strings.Contains(rec.Body.String(), `"language":"de"`) {
		t.Fatalf("the old account is still in the cache: %s", rec.Body)
	}
	if mail := ask(); !strings.Contains(mail, "Dein Anmeldecode") || !strings.Contains(mail, `<html lang="de">`) {
		t.Fatalf("not in the language of the account: %s", mail)
	}
}

func TestALanguageSavedByAnotherHubIsKnownAtOnce(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	user, login := addUser(t, server, "lena@example.com", domain.RoleViewer)
	for _, language := range []string{"de", "fr"} {
		if err := server.users.UpdateColumns(t.Context(), user.ID, map[string]any{"language": language}); err != nil {
			t.Fatal(err)
		}
		if rec := callAPI(t, server, http.MethodGet, "/api/v1/me", "", login.Token); !strings.Contains(rec.Body.String(), `"language":"`+language+`"`) {
			t.Fatalf("not %s: %s", language, rec.Body)
		}
	}
}

func TestOwnTextsOfTheSignInPageByLanguage(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	token := loginAsAdmin(t, server, "admin@example.com", "StrongPass123!")
	save := func(body string) *httptest.ResponseRecorder {
		return callAPI(t, server, http.MethodPatch, "/api/v1/settings/auth", body, token)
	}
	for _, refused := range []string{
		`{"auth_texts":{"xx":{"login_title":"A"}}}`,
		`{"auth_texts":{"de":{"smtp_password":"A"}}}`,
		`{"auth_texts":{"de":{"login_title":"` + strings.Repeat("ä", 256) + `"}}}`,
	} {
		if rec := save(refused); rec.Code != http.StatusBadRequest {
			t.Errorf("%.60s: %d", refused, rec.Code)
		}
	}
	if rec := save(`{"auth_texts":{"de":{"login_title":" Hallo ","login_subtitle":""},"fr":{"login_title":" "}}}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := save(`{"auth_brand_name":"Home"}`); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var config struct{ Texts domain.AuthTexts }
	rec := callAPI(t, server, http.MethodGet, "/api/v1/auth/config", "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Texts) != 1 || len(config.Texts["de"]) != 1 || config.Texts["de"]["login_title"] != "Hallo" {
		t.Fatalf("%v", config.Texts)
	}
}
