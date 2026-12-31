// Package gamestest has small game servers for tests.
package gamestest

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"testing"

	"portlyn/internal/games"
)

// Minecraft answers the server list and greets everybody who joins with its
// name. It returns its port on 127.0.0.1.
func Minecraft(t testing.TB, name string, players int) int {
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
			go serveMinecraft(conn, name, players)
		}
	}()
	return listener.Addr().(*net.TCPAddr).Port
}

func serveMinecraft(conn net.Conn, name string, players int) {
	defer conn.Close()
	source := bufio.NewReader(conn)
	hello, err := games.ReadHandshake(source)
	if err != nil {
		return
	}
	text := name + " says hello to " + hello.Host
	if hello.Status {
		text = fmt.Sprintf(`{"version":{"name":"1.21.4","protocol":769},"players":{"max":20,"online":%d},"description":{"text":%q}}`, players, name)
		if _, err := source.Discard(2); err != nil {
			return
		}
	}
	body := append(binary.AppendUvarint([]byte{0}, uint64(len(text))), text...)
	_, _ = conn.Write(append(binary.AppendUvarint(nil, uint64(len(body))), body...))
}

// Hello is what a Minecraft client sends first.
func Hello(host string, status bool) []byte {
	next := byte(2)
	if status {
		next = 1
	}
	body := binary.AppendUvarint([]byte{0}, 769)
	body = append(binary.AppendUvarint(body, uint64(len(host))), host...)
	body = append(body, 0x63, 0xdd, next)
	out := append(binary.AppendUvarint(nil, uint64(len(body))), body...)
	if status {
		out = append(out, 1, 0)
	}
	return out
}

// UDP starts a server that answers every packet with what reply returns.
func UDP(t testing.TB, reply func(packet []byte) []byte) int {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := conn.ReadFrom(buf)
			if err != nil {
				return
			}
			if answer := reply(buf[:n]); answer != nil {
				_, _ = conn.WriteTo(answer, from)
			}
		}
	}()
	return conn.LocalAddr().(*net.UDPAddr).Port
}

// Bedrock answers the ping of a Minecraft Bedrock client.
func Bedrock(t testing.TB, players int) int {
	return UDP(t, func(packet []byte) []byte {
		if len(packet) < 25 || packet[0] != 1 {
			return nil
		}
		text := fmt.Sprintf("MCPE;Home;800;1.21.60;%d;10;123;world;Survival;1;19132;19133;", players)
		answer := append([]byte{0x1c}, packet[1:9]...)
		answer = append(answer, 1, 2, 3, 4, 5, 6, 7, 8)
		answer = append(answer, packet[9:25]...)
		answer = binary.BigEndian.AppendUint16(answer, uint16(len(text)))
		return append(answer, text...)
	})
}

// Source answers the Source query protocol and asks for a challenge first.
func Source(t testing.TB, players int) int {
	question := []byte("\xff\xff\xff\xffTSource Engine Query\x00")
	return UDP(t, func(packet []byte) []byte {
		if !bytes.HasPrefix(packet, question) {
			return nil
		}
		if string(packet[len(question):]) != "\x0a\x0b\x0c\x0d" {
			return []byte("\xff\xff\xff\xffA\x0a\x0b\x0c\x0d")
		}
		answer := []byte("\xff\xff\xff\xffI\x11Home\x00world\x00valheim\x00Valheim\x00\x00\x00")
		answer = append(answer, byte(players), 10, 0, 'd', 'l', 0, 1)
		return append(answer, "0.220.5\x00"...)
	})
}
