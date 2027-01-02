package proxy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

func TestOnlyNamedPeopleGetIn(t *testing.T) {
	route := protectedRoute(echo(t))
	route.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{1}}
	gate := newGate(t, ManagerOptions{}, route)
	// The first account gets the number 1.
	for _, visit := range []struct {
		email  string
		status int
	}{{"lena@example.com", http.StatusOK}, {"max@example.com", http.StatusForbidden}} {
		_, handover := gate.signIn(t, visit.email, "wiki.other.test", "/")
		if rec := gate.serve(http.MethodGet, "https://wiki.other.test/", nil, hostCookie(t, handover)); rec.Code != visit.status {
			t.Errorf("%s: %d instead of %d", visit.email, rec.Code, visit.status)
		}
	}
}

// upgraded is an app that keeps an upgraded connection open until it is closed.
func upgraded(t *testing.T) string {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer connection.Close()
		_, _ = io.WriteString(connection, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\nhello\n")
		_, _ = io.Copy(io.Discard, connection)
	}))
	t.Cleanup(upstream.Close)
	return upstream.URL
}

func TestOpenConnectionsEndWithTheAccount(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, gate *gate, userID uint){
		"on this hub": func(_ *testing.T, gate *gate, userID uint) { gate.manager.EndConnections(userID) },
		"on another hub": func(t *testing.T, gate *gate, userID uint) {
			gate.manager.changes = store.NewChangeStore(gate.db)
			watch := changeWatch{}
			gate.manager.followChanges(context.Background(), &watch)
			if len(gate.manager.connections.all()) != 1 {
				t.Error("ended although the account is open")
			}
			if err := gate.users.UpdateColumns(context.Background(), userID, map[string]any{"active": false}); err != nil {
				t.Fatal(err)
			}
			gate.manager.followChanges(context.Background(), &watch)
		},
	} {
		t.Run(name, func(t *testing.T) {
			gate := newGate(t, ManagerOptions{}, protectedRoute(upgraded(t)))
			login, handover := gate.signIn(t, "lena@example.com", "wiki.other.test", "/")
			front := httptest.NewServer(gate.manager.Handler())
			defer front.Close()
			connection, err := net.Dial("tcp", front.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer connection.Close()
			_ = connection.SetDeadline(time.Now().Add(10 * time.Second))
			cookie := hostCookie(t, handover)
			_, _ = io.WriteString(connection, "GET / HTTP/1.1\r\nHost: wiki.other.test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nCookie: "+cookie.Name+"="+cookie.Value+"\r\n\r\n")
			reader := bufio.NewReader(connection)
			for {
				line, err := reader.ReadString('\n')
				if err != nil {
					t.Fatalf("no connection: %v", err)
				}
				if line == "hello\n" {
					break
				}
			}
			end(t, gate, login.User.ID)
			if _, err := reader.ReadByte(); err != io.EOF {
				t.Fatalf("still open: %v", err)
			}
			for range 100 {
				if len(gate.manager.connections.all()) == 0 {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Fatal("the connection is still remembered")
		})
	}
}
