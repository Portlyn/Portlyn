package http

import (
	"context"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net"
	"net/http"
	"net/textproto"
	"strings"
	"testing"
)

// mailbox takes one message and passes on its recipient and text.
func mailbox(t *testing.T) (int, <-chan [2]string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	received := make(chan [2]string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		client := textproto.NewConn(conn)
		_ = client.PrintfLine("220 ready")
		var recipient string
		for {
			line, err := client.ReadLine()
			if err != nil {
				return
			}
			switch command, _, _ := strings.Cut(line, " "); strings.ToUpper(command) {
			case "RCPT":
				recipient = line
			case "DATA":
				_ = client.PrintfLine("354 go on")
				text, _ := io.ReadAll(quotedprintable.NewReader(client.DotReader()))
				received <- [2]string{recipient, string(text)}
			}
			_ = client.PrintfLine("250 ok")
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port, received
}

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
	if got := <-received; !strings.Contains(got[0], "<lena@example.com>") || !strings.Contains(got[1], out.Link) {
		t.Fatalf("wrong recipient or no link: %v", got)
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
