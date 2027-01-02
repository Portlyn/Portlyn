package mail

import (
	"mime"
	stdmail "net/mail"
	"strings"
	"testing"
)

func TestHeadersWithLettersOutsideASCII(t *testing.T) {
	raw := buildMessage(SMTPConfig{FromEmail: "hub@example.com", FromName: "Müllers, Zuhause"}, nil, "Twój kod dostępu\r\nBcc: eve@example.com", "Text", "")
	head, _, _ := strings.Cut(raw, "\r\n\r\n")
	for _, letter := range head {
		if letter > 127 {
			t.Fatalf("raw letters in the header: %q", head)
		}
	}
	message, err := stdmail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil || subject != "Twój kod dostępu  Bcc: eve@example.com" || message.Header.Get("Bcc") != "" {
		t.Fatalf("%q %v", subject, err)
	}
	from, err := message.Header.AddressList("From")
	if err != nil || len(from) != 1 || from[0].Name != "Müllers, Zuhause" || from[0].Address != "hub@example.com" {
		t.Fatalf("%v %v", from, err)
	}
}
