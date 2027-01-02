package webterm

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"

	"portlyn/internal/audit"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/store/storetest"
)

type auditTrail struct {
	mu     sync.Mutex
	events []audit.AuditEvent
}

func (a *auditTrail) WriteEvent(_ context.Context, event audit.AuditEvent) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, event)
	return nil
}

func (a *auditTrail) text() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	data, _ := json.Marshal(a.events)
	return string(data)
}

type hub struct {
	*Gateway
	terminals *store.TerminalStore
	trail     *auditTrail
	logs      *bytes.Buffer
	url       string
	visit     Visit
	allowed   atomic.Bool
}

func newHub(t *testing.T, target string, options Options) *hub {
	t.Helper()
	path := filepath.Join(t.TempDir(), "portlyn.db")
	storetest.Migrated(t, path)
	db, err := store.NewDatabase(config.Config{DatabaseDriver: "sqlite", DatabasePath: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	h := &hub{terminals: store.NewTerminalStore(db), trail: &auditTrail{}, logs: &bytes.Buffer{}}
	h.allowed.Store(true)
	h.visit = Visit{
		Service: domain.Service{ID: 4, Name: "Box", TargetURL: target},
		User:    domain.User{ID: 7, Email: "lena@example.com", Role: domain.RoleAdmin},
		Refused: func(context.Context, domain.Service) Reason {
			if h.allowed.Load() {
				return ""
			}
			return AccessRemoved
		},
	}
	options.Store = h.terminals
	options.Audit = audit.NewLogger(h.trail)
	options.Logger = slog.New(slog.NewTextHandler(h.logs, nil))
	options.Dial = func(ctx context.Context, service domain.Service) (net.Conn, domain.Service, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", targetAddress(service))
		return conn, service, err
	}
	if options.check == 0 {
		options.check = 20 * time.Millisecond
	}
	h.Gateway = New(options)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.Serve(w, r, h.visit) }))
	h.url = server.URL
	t.Cleanup(func() {
		h.Shutdown()
		server.Close()
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return h
}

type page struct {
	t    *testing.T
	conn *websocket.Conn
}

func (h *hub) open(t *testing.T) *page {
	t.Helper()
	conn, _, err := websocket.Dial(context.Background(), h.url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {h.url}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	return &page{t: t, conn: conn}
}

func (p *page) say(value any) {
	p.t.Helper()
	data, _ := json.Marshal(value)
	if err := p.conn.Write(context.Background(), websocket.MessageText, data); err != nil {
		p.t.Fatal(err)
	}
}

func (p *page) read() (websocket.MessageType, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return p.conn.Read(ctx)
}

func (p *page) expect(kind string) map[string]any {
	p.t.Helper()
	for {
		messageType, data, err := p.read()
		if err != nil {
			p.t.Fatalf("waiting for %s: %v", kind, err)
		}
		var msg map[string]any
		if messageType != websocket.MessageText {
			continue
		}
		if err := json.Unmarshal(data, &msg); err != nil || msg["type"] != kind {
			p.t.Fatalf("expected %s, got %s", kind, data)
		}
		return msg
	}
}

func (p *page) expectOutput(text string) {
	p.t.Helper()
	var seen strings.Builder
	for !strings.Contains(seen.String(), text) {
		_, data, err := p.read()
		if err != nil {
			p.t.Fatalf("waiting for %q, got %q: %v", text, seen.String(), err)
		}
		seen.Write(data)
	}
}

func (p *page) expectEnd(reason Reason) {
	p.t.Helper()
	for {
		_, data, err := p.read()
		if err == nil {
			if strings.HasPrefix(string(data), `{"type"`) {
				p.t.Fatalf("expected the end, got %s", data)
			}
			continue
		}
		var closed websocket.CloseError
		if !errors.As(err, &closed) || closed.Code != closeCode || closed.Reason != string(reason) {
			p.t.Fatalf("expected %s, got %v", reason, err)
		}
		return
	}
}

func start() map[string]any {
	return map[string]any{"type": "start", "username": testLogin, "password": testPassword, "cols": 80, "rows": 24}
}

func trust() map[string]any { return map[string]any{"type": "host_key", "trust": true} }

// signedIn opens a session of an admin that confirmed the host key.
func (h *hub) signedIn(t *testing.T) *page {
	t.Helper()
	p := h.open(t)
	p.say(start())
	p.expect("host_key")
	p.say(trust())
	p.expect("connected")
	return p
}

func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for range 200 {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(what)
}

func TestShellInTheBrowser(t *testing.T) {
	server := startSSHServer(t, withPassword)
	h := newHub(t, "ssh://"+server.address, Options{})
	p := h.open(t)
	p.say(start())
	if got := p.expect("host_key")["fingerprint"]; got != ssh.FingerprintSHA256(server.hostKey.PublicKey()) {
		t.Fatalf("fingerprint %v", got)
	}
	p.say(trust())
	p.expect("connected")
	p.expectOutput("size 80x24")
	p.say(map[string]any{"type": "resize", "cols": 132, "rows": 43})
	p.expectOutput("size 132x43")
	if err := p.conn.Write(context.Background(), websocket.MessageBinary, []byte("private words\n")); err != nil {
		t.Fatal(err)
	}
	p.expectOutput("you said private words")

	sessions, err := h.terminals.ListSessions(context.Background(), 4)
	if err != nil || len(sessions) != 1 || sessions[0].UserEmail != "lena@example.com" || sessions[0].Login != testLogin {
		t.Fatalf("sessions %+v %v", sessions, err)
	}
	_ = p.conn.Write(context.Background(), websocket.MessageBinary, []byte("exit\n"))
	p.expectEnd(Exited)
	eventually(t, "the session stays in the list", func() bool {
		sessions, _ := h.terminals.ListSessions(context.Background(), 0)
		return len(sessions) == 0
	})
	trail := h.trail.text()
	for _, expected := range []string{"host_key_confirmed", "terminal_session_started", "terminal_session_ended", server.address, `"reason":"exited"`} {
		if !strings.Contains(trail, expected) {
			t.Errorf("%s is missing in %s", expected, trail)
		}
	}
	for _, secret := range []string{testPassword, "private words"} {
		if strings.Contains(trail+h.logs.String(), secret) {
			t.Errorf("%q was logged", secret)
		}
	}
}

func TestOnlyAdminsConfirmTheHostKey(t *testing.T) {
	server := startSSHServer(t, withPassword)
	h := newHub(t, "ssh://"+server.address, Options{})
	h.visit.User.Role = domain.RoleViewer
	p := h.open(t)
	p.say(start())
	p.expectEnd(HostKeyUnknown)

	h.visit.User.Role = domain.RoleAdmin
	p = h.open(t)
	p.say(start())
	p.expect("host_key")
	p.say(map[string]any{"type": "host_key"})
	p.expectEnd(HostKeyNotTrusted)
	h.signedIn(t)

	h.visit.User.Role = domain.RoleViewer
	p = h.open(t)
	p.say(start())
	p.expect("connected")
}

func TestAChangedHostKeyStopsEverybody(t *testing.T) {
	tried := atomic.Bool{}
	server := startSSHServer(t, func(config *ssh.ServerConfig) {
		config.PasswordCallback = func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			tried.Store(true)
			return nil, nil
		}
	})
	h := newHub(t, "ssh://"+server.address, Options{})
	other, _ := newSigner(t)
	for name, algorithm := range map[string]string{"same kind": other.PublicKey().Type(), "other kind": ssh.KeyAlgoRSA} {
		t.Run(name, func(t *testing.T) {
			_ = h.terminals.DeleteHostKeys(context.Background(), 4, "")
			if _, err := h.terminals.SaveHostKey(context.Background(), domain.ServiceHostKey{ServiceID: 4, Target: server.address, Algorithm: algorithm, PublicKey: "AAAA"}, nil); err != nil {
				t.Fatal(err)
			}
			p := h.open(t)
			p.say(start())
			p.expectEnd(HostKeyChanged)
			if tried.Load() {
				t.Fatal("the password went to an unknown machine")
			}
		})
	}
}

func TestEveryTargetHasItsOwnHostKey(t *testing.T) {
	first, second := startSSHServer(t, withPassword), startSSHServer(t, withPassword)
	h := newHub(t, "ssh://"+first.address, Options{})
	h.visit.Service.Targets = []domain.ServiceTarget{{ID: 1, URL: "ssh://" + first.address}, {ID: 2, URL: "ssh://" + second.address}}
	var answering atomic.Int32
	h.Dial = func(ctx context.Context, service domain.Service) (net.Conn, domain.Service, error) {
		machine := service.At(service.Targets[answering.Load()])
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", targetAddress(machine))
		return conn, machine, err
	}
	h.keepHostKey(t, first)
	answering.Store(1)
	h.keepHostKey(t, second)
	h.visit.User.Role = domain.RoleViewer
	for index, server := range []*sshServer{first, second} {
		answering.Store(int32(index))
		p := h.open(t)
		p.say(start())
		p.expect("connected")
		sessions, err := h.terminals.ListSessions(context.Background(), 4)
		if err != nil || len(sessions) == 0 || sessions[0].Target != server.address {
			t.Fatalf("the list does not name the machine: %+v %v", sessions, err)
		}
	}
}

func TestWaysToSignIn(t *testing.T) {
	_, private := newSigner(t)
	public, err := ssh.NewPublicKey(private.Public())
	if err != nil {
		t.Fatal(err)
	}
	locked, err := ssh.MarshalPrivateKeyWithPassphrase(private, "", []byte("open sesame"))
	if err != nil {
		t.Fatal(err)
	}
	server := startSSHServer(t, func(config *ssh.ServerConfig) {
		config.PublicKeyCallback = func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), public.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("unknown key")
		}
		config.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			for _, step := range [][2]string{{"Password: ", testPassword}, {"Verification code: ", testCode}} {
				answers, err := ask("", "", []string{step[0]}, []bool{false})
				if err != nil || len(answers) != 1 || answers[0] != step[1] {
					return nil, errors.New("wrong")
				}
			}
			return nil, nil
		}
	})
	h := newHub(t, "ssh://"+server.address, Options{})
	h.keepHostKey(t, server)

	t.Run("password and code", func(t *testing.T) {
		p := h.open(t)
		p.say(start())
		question := p.expect("prompt")["questions"].([]any)[0].(map[string]any)
		if question["text"] != "Verification code" || question["echo"] != false {
			t.Fatalf("question %v", question)
		}
		p.say(map[string]any{"type": "answers", "answers": []string{testCode}})
		p.expect("connected")
	})
	t.Run("key with a passphrase", func(t *testing.T) {
		p := h.open(t)
		p.say(map[string]any{"type": "start", "username": testLogin, "private_key": string(pem.EncodeToMemory(locked)), "cols": 80, "rows": 24})
		p.expect("prompt")
		p.say(map[string]any{"type": "answers", "answers": []string{"open sesame"}})
		p.expect("connected")
	})
	t.Run("wrong passphrase", func(t *testing.T) {
		p := h.open(t)
		p.say(map[string]any{"type": "start", "username": testLogin, "private_key": string(pem.EncodeToMemory(locked))})
		p.expect("prompt")
		p.say(map[string]any{"type": "answers", "answers": []string{"nope"}})
		p.expectEnd(PassphraseWrong)
	})
	t.Run("no key at all", func(t *testing.T) {
		p := h.open(t)
		p.say(map[string]any{"type": "start", "username": testLogin, "private_key": "hello"})
		p.expectEnd(KeyUnreadable)
	})
}

func TestExpiredPassword(t *testing.T) {
	server := startSSHServer(t, func(config *ssh.ServerConfig) {
		config.KeyboardInteractiveCallback = func(_ ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
			for _, text := range []string{"Password: ", "New password: "} {
				if _, err := ask("", "", []string{text}, []bool{false}); err != nil {
					return nil, err
				}
			}
			return nil, nil
		}
	})
	h := newHub(t, "ssh://"+server.address, Options{})
	h.keepHostKey(t, server)
	p := h.open(t)
	p.say(start())
	if question := p.expect("prompt")["questions"].([]any)[0].(map[string]any); question["text"] != "New password" {
		t.Fatalf("asked for %v", question["text"])
	}
}

func (h *hub) keepHostKey(t *testing.T, server *sshServer) {
	t.Helper()
	p := h.open(t)
	p.say(start())
	p.expect("host_key")
	p.say(trust())
	eventually(t, "the host key was not saved", func() bool {
		_, err := h.terminals.HostKey(context.Background(), 4, server.address)
		return err == nil
	})
	_ = p.conn.CloseNow()
}

func TestWrongPassword(t *testing.T) {
	server := startSSHServer(t, withPassword)
	h := newHub(t, "ssh://"+server.address, Options{})
	h.signedIn(t)
	p := h.open(t)
	wrong := start()
	wrong["password"] = "guess"
	p.say(wrong)
	p.expectEnd(LoginFailed)
	eventually(t, "the refused sign-in is not in the audit log", func() bool {
		return strings.Contains(h.trail.text(), "terminal_session_refused")
	})
	if strings.Contains(h.trail.text(), "guess") {
		t.Fatal("the password was logged")
	}
}

func TestSessionsEndWhenTheyAreNoLongerWanted(t *testing.T) {
	server := startSSHServer(t, withPassword)
	t.Run("ended by an admin on this hub", func(t *testing.T) {
		h := newHub(t, "ssh://"+server.address, Options{check: time.Hour})
		p := h.signedIn(t)
		sessions, _ := h.terminals.ListSessions(context.Background(), 0)
		h.End(sessions[0].ID)
		p.expectEnd(EndedByAdmin)
	})
	t.Run("ended by an admin on another hub", func(t *testing.T) {
		h := newHub(t, "ssh://"+server.address, Options{})
		p := h.signedIn(t)
		sessions, _ := h.terminals.ListSessions(context.Background(), 0)
		if err := h.terminals.RequestEnd(context.Background(), sessions[0].ID); err != nil {
			t.Fatal(err)
		}
		p.expectEnd(EndedByAdmin)
	})
	t.Run("access taken away", func(t *testing.T) {
		h := newHub(t, "ssh://"+server.address, Options{})
		p := h.signedIn(t)
		h.allowed.Store(false)
		p.expectEnd(AccessRemoved)
	})
	t.Run("nobody types", func(t *testing.T) {
		h := newHub(t, "ssh://"+server.address, Options{idle: 200 * time.Millisecond})
		h.signedIn(t).expectEnd(Idle)
	})
	t.Run("the hub stops", func(t *testing.T) {
		h := newHub(t, "ssh://"+server.address, Options{})
		p := h.signedIn(t)
		h.Shutdown()
		p.expectEnd(HubStopped)
		if !strings.Contains(h.trail.text(), `"reason":"hub_stopped"`) {
			t.Fatal("the end is missing in the audit log")
		}
	})
}

func TestStuckPageDoesNotHoldUpTheHub(t *testing.T) {
	server := startSSHServer(t, withPassword)
	h := newHub(t, "ssh://"+server.address, Options{})
	p := h.signedIn(t)
	if err := p.conn.Write(context.Background(), websocket.MessageBinary, []byte("flood\n")); err != nil {
		t.Fatal(err)
	}
	for range 200 {
		p.say(map[string]any{"type": "shown", "bytes": 1 << 30})
		time.Sleep(5 * time.Millisecond)
	}
	started := time.Now()
	h.Shutdown()
	if took := time.Since(started); took > 8*time.Second {
		t.Fatalf("stopping took %s", took)
	}
}

func TestSessionsOfAHubThatIsGone(t *testing.T) {
	h := newHub(t, "ssh://127.0.0.1:1", Options{})
	long := time.Now().UTC().Add(-time.Hour)
	if err := h.terminals.CreateSession(context.Background(), &domain.TerminalSession{ServiceID: 4, UserID: 7, StartedAt: long, SeenAt: long}); err != nil {
		t.Fatal(err)
	}
	h.removeAbandoned(context.Background())
	h.removeAbandoned(context.Background())
	if count := strings.Count(h.trail.text(), "terminal_session_ended"); count != 1 {
		t.Fatalf("the end was logged %d times", count)
	}
}

func TestLimitOfSessionsPerUser(t *testing.T) {
	h := newHub(t, "ssh://127.0.0.1:1", Options{})
	for range maxSessionsPerUser {
		if err := h.terminals.CreateSession(context.Background(), &domain.TerminalSession{ServiceID: 9, UserID: 7, SeenAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	h.open(t).expectEnd(TooManySessions)
}

func TestTargetsThatDoNotAnswer(t *testing.T) {
	h := newHub(t, "ssh://127.0.0.1:1", Options{})
	p := h.open(t)
	p.say(start())
	p.expectEnd(Refused)
	if err := h.Probe(context.Background(), h.visit.Service); !errors.Is(err, Refused) {
		t.Fatalf("probe says %v", err)
	}

	silent := listen(t, func(conn net.Conn) { _ = conn.Close() })
	h.visit.Service.TargetURL = "ssh://" + silent
	p = h.open(t)
	p.say(start())
	p.expectEnd(WrongProtocol)
	if err := h.Probe(context.Background(), h.visit.Service); !errors.Is(err, WrongProtocol) {
		t.Fatalf("probe says %v", err)
	}
	h.visit.Service.TargetURL = "ssh://" + startSSHServer(t, withPassword).address
	if err := h.Probe(context.Background(), h.visit.Service); err != nil {
		t.Fatalf("probe says %v", err)
	}
}

func TestOtherWebsitesCannotOpenSessions(t *testing.T) {
	h := newHub(t, "ssh://127.0.0.1:1", Options{})
	for _, origin := range []string{"", "https://evil.example.com", "null", strings.Replace(h.url, "http://", "ftp://", 1)} {
		conn, response, err := websocket.Dial(context.Background(), h.url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": {origin}}})
		if err == nil {
			_ = conn.CloseNow()
			t.Fatalf("origin %q was accepted", origin)
		}
		if response == nil || response.StatusCode != http.StatusForbidden {
			t.Fatalf("origin %q: %v", origin, err)
		}
	}
}

func TestVNCCarriesBytesBothWays(t *testing.T) {
	target := listen(t, func(conn net.Conn) {
		_, _ = conn.Write([]byte("RFB 003.008\n"))
		buffer := make([]byte, 64)
		for {
			n, err := conn.Read(buffer)
			if err != nil {
				return
			}
			_, _ = conn.Write(append([]byte("got "), buffer[:n]...))
		}
	})
	h := newHub(t, "vnc://"+target, Options{idle: 400 * time.Millisecond})
	p := h.open(t)
	p.expectOutput("RFB 003.008\n")
	if err := p.conn.Write(context.Background(), websocket.MessageBinary, []byte("RFB 003.008\n")); err != nil {
		t.Fatal(err)
	}
	p.expectOutput("got RFB 003.008\n")

	// Asking for pictures does not count as somebody being there.
	go func() {
		for p.conn.Write(context.Background(), websocket.MessageBinary, []byte{3, 1, 0, 0}) == nil {
			time.Sleep(20 * time.Millisecond)
		}
	}()
	p.expectEnd(Idle)
}
