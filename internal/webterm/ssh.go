package webterm

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const keepaliveInterval = 30 * time.Second

// request is everything the page can send as text. Keystrokes are binary.
type request struct {
	Type       string   `json:"type"`
	Username   string   `json:"username"`
	Password   string   `json:"password"`
	PrivateKey string   `json:"private_key"`
	Trust      bool     `json:"trust"`
	Answers    []string `json:"answers"`
	Cols       int      `json:"cols"`
	Rows       int      `json:"rows"`
	Bytes      int      `json:"bytes"`
}

type question struct {
	Text string `json:"text"`
	Echo bool   `json:"echo"`
}

type prompt struct {
	Type      string     `json:"type"`
	Text      string     `json:"text"`
	Questions []question `json:"questions"`
}

type terminalSize struct{ cols, rows int }

func (t *terminalSize) set(cols, rows int) {
	t.cols, t.rows = min(max(cols, 1), 1000), min(max(rows, 1), 1000)
}

// await waits for one kind of message. Before the shell is there the page can
// also send its size, which comes with the start again.
func (s *session) await(ctx context.Context, kind string) (request, error) {
	for {
		msg, err := s.next(ctx)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				err = LoginTimeout
			}
			return request{}, err
		}
		var req request
		if msg.binary || json.Unmarshal(msg.data, &req) != nil {
			continue
		}
		s.active()
		if req.Type == kind {
			return req, nil
		}
	}
}

func (s *session) ask(ctx context.Context, text string, questions []question) ([]string, error) {
	if err := s.tell(ctx, prompt{Type: "prompt", Text: text, Questions: questions}); err != nil {
		return nil, ClosedByUser
	}
	req, err := s.await(ctx, "answers")
	if err != nil {
		return nil, err
	}
	if len(req.Answers) != len(questions) {
		return nil, LoginFailed
	}
	return req.Answers, nil
}

func (s *session) runSSH(ctx context.Context) error {
	loginCtx, stop := context.WithTimeout(ctx, loginTimeout)
	defer stop()
	start, err := s.await(loginCtx, "start")
	if err != nil {
		return err
	}
	size := terminalSize{}
	size.set(start.Cols, start.Rows)
	login := strings.TrimSpace(start.Username)
	client, err := s.signIn(loginCtx, ctx, login, start)
	if err != nil {
		if loginCtx.Err() != nil && ctx.Err() == nil {
			return LoginTimeout
		}
		return err
	}
	defer func() { _ = client.Close() }()
	stop()
	return s.shell(ctx, client, login, size)
}

// signIn keeps the credentials no longer than the handshake takes.
func (s *session) signIn(loginCtx, ctx context.Context, login string, start request) (*ssh.Client, error) {
	methods, err := s.loginMethods(loginCtx, start)
	if err != nil {
		return nil, err
	}
	check, err := s.hostKeyCheck(loginCtx)
	if err != nil {
		return nil, err
	}
	conn, err := s.gateway.dial(loginCtx, s.visit.Service)
	if err != nil {
		return nil, err
	}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	stop := context.AfterFunc(loginCtx, func() { _ = conn.Close() })
	defer stop()
	sshConn, channels, requests, err := ssh.NewClientConn(conn, s.item.Target, &ssh.ClientConfig{
		User:              login,
		Auth:              methods,
		HostKeyCallback:   check.callback(loginCtx),
		HostKeyAlgorithms: check.algorithms(),
		ClientVersion:     "SSH-2.0-Portlyn",
	})
	if err != nil {
		_ = conn.Close()
		return nil, check.explain(err)
	}
	return ssh.NewClient(sshConn, channels, requests), nil
}

func (s *session) loginMethods(ctx context.Context, start request) ([]ssh.AuthMethod, error) {
	var methods []ssh.AuthMethod
	if strings.TrimSpace(start.PrivateKey) != "" {
		signer, err := s.parseKey(ctx, []byte(start.PrivateKey))
		if err != nil {
			return nil, err
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	password := start.Password
	typed := func(text string) (string, error) {
		if password != "" {
			value := password
			password = ""
			return value, nil
		}
		answers, err := s.ask(ctx, "", []question{{Text: text}})
		if err != nil {
			return "", err
		}
		return answers[0], nil
	}
	return append(methods,
		ssh.KeyboardInteractive(func(_, instruction string, texts []string, echos []bool) ([]string, error) {
			if len(texts) == 0 {
				return nil, nil
			}
			if len(texts) == 1 && !echos[0] && strings.Contains(strings.ToLower(texts[0]), "password") {
				value, err := typed(label(texts[0]))
				return []string{value}, err
			}
			questions := make([]question, len(texts))
			for i, text := range texts {
				questions[i] = question{Text: label(text), Echo: echos[i]}
			}
			return s.ask(ctx, strings.TrimSpace(instruction), questions)
		}),
		ssh.PasswordCallback(func() (string, error) { return typed("Password") }),
	), nil
}

func label(prompt string) string { return strings.TrimRight(strings.TrimSpace(prompt), ":") }

func (s *session) parseKey(ctx context.Context, pem []byte) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(pem)
	var locked *ssh.PassphraseMissingError
	if !errors.As(err, &locked) {
		if err != nil {
			return nil, KeyUnreadable
		}
		return signer, nil
	}
	answers, err := s.ask(ctx, "", []question{{Text: "Passphrase of the key"}})
	if err != nil {
		return nil, err
	}
	signer, err = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(answers[0]))
	if errors.Is(err, x509.IncorrectPasswordError) {
		return nil, PassphraseWrong
	}
	if err != nil {
		return nil, KeyUnreadable
	}
	return signer, nil
}

func (s *session) shell(ctx context.Context, client *ssh.Client, login string, size terminalSize) error {
	shell, err := client.NewSession()
	if err != nil {
		return ShellRefused
	}
	defer func() { _ = shell.Close() }()
	stdin, err := shell.StdinPipe()
	if err != nil {
		return err
	}
	shown := newFlow()
	output := writerFunc(func(data []byte) (int, error) {
		err := s.send(ctx, data)
		shown.sent(ctx, len(data))
		return len(data), err
	})
	shell.Stdout, shell.Stderr = output, output
	if err := shell.RequestPty("xterm-256color", size.rows, size.cols, ssh.TerminalModes{ssh.ECHO: 1}); err != nil {
		return ShellRefused
	}
	s.begin(ctx, login)
	if err := s.tell(ctx, map[string]string{"type": "connected"}); err != nil {
		return ClosedByUser
	}
	if err := shell.Shell(); err != nil {
		return ShellRefused
	}
	go s.pumpInput(ctx, shell, stdin, shown)
	go s.keepalive(ctx, client)
	err = shell.Wait()
	var exit *ssh.ExitError
	if err == nil || errors.As(err, &exit) {
		return Exited
	}
	return ConnectionLost
}

func (s *session) pumpInput(ctx context.Context, shell *ssh.Session, stdin io.Writer, shown *flow) {
	for {
		msg, err := s.next(ctx)
		if err != nil {
			return
		}
		if msg.binary {
			s.active()
			if _, err := stdin.Write(msg.data); err != nil {
				return
			}
			continue
		}
		var req request
		if json.Unmarshal(msg.data, &req) != nil {
			continue
		}
		switch req.Type {
		case "shown":
			shown.acknowledge(req.Bytes)
		case "resize":
			var size terminalSize
			size.set(req.Cols, req.Rows)
			_ = shell.WindowChange(size.rows, size.cols)
		}
	}
}

// keepalive notices a target or node that is gone without a word.
func (s *session) keepalive(ctx context.Context, client *ssh.Client) {
	ticker := time.NewTicker(keepaliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		lost := time.AfterFunc(keepaliveInterval, func() { s.cancel(ConnectionLost) })
		_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
		lost.Stop()
		if err != nil {
			return
		}
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(data []byte) (int, error) { return f(data) }
