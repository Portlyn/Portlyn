package http

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"strings"
	"testing"
)

func TestFailedTestEmailNamesTheReason(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	token := loginAsAdmin(t, server, "mail@example.com", "StrongPass123!")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(conn, "220 ready\r\n")
			lines := bufio.NewScanner(conn)
			for lines.Scan() {
				if strings.HasPrefix(lines.Text(), "MAIL") {
					fmt.Fprint(conn, "550 5.7.1 Sender not allowed\r\n")
				} else {
					fmt.Fprint(conn, "250 ok\r\n")
				}
			}
		}
	}()
	settings := fmt.Sprintf(`{"smtp_enabled":true,"smtp_host":"127.0.0.1","smtp_port":%d,"smtp_from_email":"hub@example.com","smtp_encryption":"none"}`, listener.Addr().(*net.TCPAddr).Port)
	if rec := callAPI(t, server, http.MethodPatch, "/api/v1/settings/auth", settings, token); rec.Code != http.StatusOK {
		t.Fatal(rec.Body.String())
	}
	rec := callAPI(t, server, http.MethodPost, "/api/v1/settings/auth/test-email", `{"email":"ada@example.com"}`, token)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "Sender not allowed") {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}
