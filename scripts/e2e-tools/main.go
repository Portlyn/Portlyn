// Command e2e-tools holds what the browser tests cannot do in Node: an SSH
// server and a small country database.
package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
	"golang.org/x/crypto/ssh"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) != 4 {
		log.Fatal("usage: e2e-tools <country file> <ssh user> <ssh password>")
	}
	if err := writeCountries(os.Args[1]); err != nil {
		log.Fatal(err)
	}
	if err := serveSSH(os.Args[2], os.Args[3]); err != nil {
		log.Fatal(err)
	}
}

func writeCountries(path string) error {
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType: "GeoLite2-Country", Description: map[string]string{"en": "A few networks for tests"}, IncludeReservedNetworks: true,
	})
	if err != nil {
		return err
	}
	insert := func(network *net.IPNet, code string) error {
		return tree.Insert(network, mmdbtype.Map{"country": mmdbtype.Map{"iso_code": mmdbtype.String(code)}})
	}
	for network, code := range map[string]string{
		"203.0.113.0/24": "FR", "198.51.100.0/24": "DE", "8.8.8.0/24": "US", "193.0.6.0/24": "NL", "133.11.0.0/24": "JP", "2001:67c:2e8::/48": "NL",
	} {
		_, block, err := net.ParseCIDR(network)
		if err != nil {
			return err
		}
		if err := insert(block, code); err != nil {
			return err
		}
	}
	// The hub refuses files that are too small to know every country.
	for i := range 1 << 18 {
		block := &net.IPNet{IP: make(net.IP, net.IPv6len), Mask: net.CIDRMask(34, 128)}
		binary.BigEndian.PutUint32(block.IP, 0x24000000|uint32(i>>2))
		block.IP[4] = byte(i&3) << 6
		if err := insert(block, []string{"JP", "KR"}[i&1]); err != nil {
			return err
		}
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	_, err = tree.WriteTo(file)
	return errors.Join(err, file.Close())
}

func serveSSH(user, password string) error {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		return err
	}
	config := &ssh.ServerConfig{PasswordCallback: func(meta ssh.ConnMetadata, given []byte) (*ssh.Permissions, error) {
		if meta.User() == user && string(given) == password {
			return nil, nil
		}
		return nil, errors.New("refused")
	}}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	fmt.Println(listener.Addr().(*net.TCPAddr).Port)
	for {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		go shells(conn, config)
	}
}

func shells(conn net.Conn, config *ssh.ServerConfig) {
	defer func() { _ = conn.Close() }()
	_, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for wanted := range channels {
		if wanted.ChannelType() != "session" {
			_ = wanted.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		channel, asked, err := wanted.Accept()
		if err != nil {
			return
		}
		go func() {
			for request := range asked {
				_ = request.Reply(true, nil)
				if request.Type == "shell" {
					go shell(channel)
				}
			}
		}()
	}
}

// shell answers every line with the same line in capitals.
func shell(channel ssh.Channel) {
	defer func() { _ = channel.Close() }()
	_, _ = io.WriteString(channel, "Welcome to the test\r\n$ ")
	input := bufio.NewReader(channel)
	for {
		line, err := input.ReadString('\r')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		if line == "exit" {
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			return
		}
		_, _ = fmt.Fprintf(channel, "%s\r\n%s\r\n$ ", line, strings.ToUpper(line))
	}
}
