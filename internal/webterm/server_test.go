package webterm

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"testing"

	"golang.org/x/crypto/ssh"
)

const (
	testLogin    = "root"
	testPassword = "correct horse"
	testCode     = "424242"
)

// sshServer has a shell that repeats every line and tells about its window.
type sshServer struct {
	address string
	hostKey ssh.Signer
}

func newSigner(t *testing.T) (ssh.Signer, ed25519.PrivateKey) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	return signer, private
}

func startSSHServer(t *testing.T, configure func(*ssh.ServerConfig)) *sshServer {
	t.Helper()
	server := &sshServer{}
	server.hostKey, _ = newSigner(t)
	config := &ssh.ServerConfig{}
	configure(config)
	config.AddHostKey(server.hostKey)
	server.address = listen(t, func(conn net.Conn) { serveSSH(conn, config) })
	return server
}

func listen(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go handle(conn)
		}
	}()
	return listener.Addr().String()
}

func withPassword(config *ssh.ServerConfig) {
	config.PasswordCallback = func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		if conn.User() == testLogin && string(password) == testPassword {
			return nil, nil
		}
		return nil, fmt.Errorf("wrong")
	}
}

func serveSSH(conn net.Conn, config *ssh.ServerConfig) {
	defer func() { _ = conn.Close() }()
	server, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer func() { _ = server.Close() }()
	go ssh.DiscardRequests(requests)
	for incoming := range channels {
		channel, requests, err := incoming.Accept()
		if err != nil {
			return
		}
		go serveShell(channel, requests)
	}
}

func serveShell(channel ssh.Channel, requests <-chan *ssh.Request) {
	for req := range requests {
		switch req.Type {
		case "pty-req":
			size := req.Payload[4+binary.BigEndian.Uint32(req.Payload):]
			_, _ = fmt.Fprintf(channel, "size %dx%d\r\n", binary.BigEndian.Uint32(size), binary.BigEndian.Uint32(size[4:]))
		case "window-change":
			_, _ = fmt.Fprintf(channel, "size %dx%d\r\n", binary.BigEndian.Uint32(req.Payload), binary.BigEndian.Uint32(req.Payload[4:]))
		case "shell":
			go func() {
				lines := bufio.NewScanner(channel)
				for lines.Scan() {
					if lines.Text() == "exit" {
						_, _ = channel.SendRequest("exit-status", false, []byte{0, 0, 0, 3})
						_ = channel.Close()
						return
					}
					for lines.Text() == "flood" {
						if _, err := channel.Write(make([]byte, 32<<10)); err != nil {
							return
						}
					}
					_, _ = fmt.Fprintf(channel, "you said %s\r\n", lines.Text())
				}
			}()
		}
		if req.WantReply {
			_ = req.Reply(true, nil)
		}
	}
}
