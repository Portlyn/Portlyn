package http

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

func TestAnInvitationIsMailed(t *testing.T) {
	h := newPeopleHub(t)
	if out := h.invite(map[string]any{"email": "early@example.com"}); out.Mail != mailOff {
		t.Fatalf("without a mail server: %q", out.Mail)
	}

	port, received := mailbox(t)
	settings, err := h.appSettings.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.SMTPEnabled, settings.SMTPHost, settings.SMTPPort, settings.SMTPFromEmail = true, "127.0.0.1", port, "hub@example.com"
	settings.SMTPEncryption = "none"
	if err := h.appSettings.Upsert(context.Background(), settings); err != nil {
		t.Fatal(err)
	}

	out := h.invite(map[string]any{"email": "lena@example.com"})
	if out.Mail != mailSent {
		t.Fatalf("not sent: %q", out.Mail)
	}
	if got := <-received; !strings.Contains(got, "<lena@example.com>") || !strings.Contains(got, out.Link) || !strings.Contains(got, "Set up your account") {
		t.Fatalf("wrong recipient or no link: %s", got)
	}
	if err := h.db.Model(&domain.User{}).Where("email = ?", "admin@example.com").Update("language", "de").Error; err != nil {
		t.Fatal(err)
	}
	h.auth.InvalidateAll()
	h.invite(map[string]any{"email": "max@example.com"})
	if got := <-received; !strings.Contains(got, "Du bist zu ") || !strings.Contains(got, "Richte dein Konto ein") || !strings.Contains(got, `lang="de"`) {
		t.Fatalf("not in the language of the admin: %s", got)
	}

	settings.SMTPPort = 1
	if err := h.appSettings.Upsert(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	var again sent
	h.want(http.StatusOK, http.MethodPost, fmt.Sprintf("/invitations/%d/renew", out.ID), nil, h.admin, &again)
	if again.Mail != mailFailed || again.Link == "" || again.Link == out.Link {
		t.Fatalf("a failed mail has to be told together with a new link: %+v", again)
	}
}
