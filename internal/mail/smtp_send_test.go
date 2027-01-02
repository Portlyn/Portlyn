package mail

import (
	"bufio"
	"net"
	"strings"
	"testing"
)

// mailServer talks to one client and answers the message itself with verdict.
func mailServer(t *testing.T, verdict string) (SMTPConfig, <-chan []string) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	seen := make(chan []string, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		var lines []string
		defer func() { seen <- lines }()
		say := func(line string) { _, _ = conn.Write([]byte(line + "\r\n")) }
		say("220 ready")
		reader, inMessage := bufio.NewReader(conn), false
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			lines = append(lines, line)
			switch {
			case inMessage && line == ".":
				inMessage = false
				say(verdict)
			case inMessage:
			case line == "DATA":
				inMessage = true
				say("354 go")
			case line == "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	return SMTPConfig{Enabled: true, Host: "127.0.0.1", Port: port, FromEmail: "hub@example.com", Encryption: "none"}, seen
}

func TestRefusedMessageIsAnError(t *testing.T) {
	cfg, _ := mailServer(t, "554 5.7.1 looks like spam")
	err := Send(cfg, []string{"ada@example.com"}, "Hi", "Text", "")
	if err == nil || !strings.Contains(err.Error(), "looks like spam") {
		t.Fatalf("got %v", err)
	}
}

func TestEnvelopeAndRecipient(t *testing.T) {
	cfg, seen := mailServer(t, "250 queued")
	if err := Send(cfg, []string{"ada@example.com"}, "Hi", "Text", ""); err != nil {
		t.Fatal(err)
	}
	all := strings.Join(<-seen, "\n")
	for _, want := range []string{"EHLO example.com\n", "\nTo: <ada@example.com>\n"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q is missing in\n%s", want, all)
		}
	}
}

func TestSeveralRecipientsDoNotSeeEachOther(t *testing.T) {
	cfg, seen := mailServer(t, "250 queued")
	if err := Send(cfg, []string{"ada@example.com", "bob@example.com"}, "Hi", "Text", ""); err != nil {
		t.Fatal(err)
	}
	_, message, _ := strings.Cut(strings.Join(<-seen, "\n"), "\nDATA\n")
	if strings.Contains(message, "ada@") || strings.Contains(message, "bob@") {
		t.Fatal(message)
	}
}
