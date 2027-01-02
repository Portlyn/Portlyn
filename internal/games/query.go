package games

import (
	"bytes"
	"encoding/binary"
	"net"
	"strconv"
	"strings"
	"time"
)

const queryRepeat = 700 * time.Millisecond

// exchange repeats the question, UDP may lose it.
func exchange(conn net.Conn, question []byte) ([]byte, error) {
	var deadline time.Time
	buf := make([]byte, 4096)
	for range 3 {
		if _, err := conn.Write(question); err != nil {
			return nil, err
		}
		deadline = time.Now().Add(queryRepeat)
		if err := conn.SetReadDeadline(deadline); err != nil {
			return nil, err
		}
		n, err := conn.Read(buf)
		if err == nil {
			return buf[:n], nil
		}
		if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
			return nil, err
		}
	}
	return nil, errAnswer
}

var raknetMagic = []byte{0x00, 0xff, 0xff, 0x00, 0xfe, 0xfe, 0xfe, 0xfe, 0xfd, 0xfd, 0xfd, 0xfd, 0x12, 0x34, 0x56, 0x78}

func askBedrock(conn net.Conn) (Info, error) {
	question := binary.BigEndian.AppendUint64([]byte{0x01}, uint64(time.Now().UnixMilli()))
	question = append(question, raknetMagic...)
	question = append(question, "portlyn."...)
	answer, err := exchange(conn, question)
	if err != nil {
		return Info{}, err
	}
	// Type, time, server id, magic and the length of the text.
	const head = 1 + 8 + 8 + 16 + 2
	if len(answer) < head || answer[0] != 0x1c || !bytes.Equal(answer[17:33], raknetMagic) {
		return Info{}, errAnswer
	}
	// MCPE;name;protocol;version;players;most players;...
	fields := strings.Split(string(answer[head:]), ";")
	if len(fields) < 6 {
		return Info{}, errAnswer
	}
	players, playersErr := strconv.Atoi(fields[4])
	most, mostErr := strconv.Atoi(fields[5])
	if playersErr != nil || mostErr != nil {
		return Info{}, errAnswer
	}
	return Info{Players: players, MaxPlayers: most, Version: fields[3]}, nil
}

var a2sQuestion = []byte("\xff\xff\xff\xffTSource Engine Query\x00")

func askA2S(conn net.Conn) (Info, error) {
	answer, err := exchange(conn, a2sQuestion)
	for range 3 {
		if err != nil || len(answer) != 9 || answer[4] != 'A' {
			break
		}
		answer, err = exchange(conn, append(bytes.Clone(a2sQuestion), answer[5:9]...))
	}
	if err != nil {
		return Info{}, err
	}
	if len(answer) < 6 || !bytes.HasPrefix(answer, []byte("\xff\xff\xff\xffI")) {
		return Info{}, errAnswer
	}
	// Name, map, folder and game come before the numbers.
	rest := answer[6:]
	for range 4 {
		_, after, found := bytes.Cut(rest, []byte{0})
		if !found {
			return Info{}, errAnswer
		}
		rest = after
	}
	// App id, players, most players, bots, type, system, password, cheat guard.
	if len(rest) < 9 {
		return Info{}, errAnswer
	}
	version, _, _ := bytes.Cut(rest[9:], []byte{0})
	return Info{Players: int(rest[2]), MaxPlayers: int(rest[3]), Version: string(version)}, nil
}
