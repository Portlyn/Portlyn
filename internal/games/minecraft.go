package games

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"unicode/utf16"
)

const (
	// A handshake holds a name of up to 255 characters. Forge and some proxies
	// append their own data to it.
	maxHandshake    = 2048
	maxStatusAnswer = 1 << 20

	minecraftStatus = 1
)

var ErrNotMinecraft = errors.New("not a minecraft handshake")

// Handshake is the first thing a Minecraft client sends.
type Handshake struct {
	Host     string
	Protocol int32
	// Status is true for the server list, false when the player joins.
	Status bool
	// Legacy is set for clients up to 1.6. They cannot be routed.
	Legacy bool
	// Raw has the bytes read so far, the target needs them as well.
	Raw []byte
}

type recorder struct {
	source *bufio.Reader
	raw    bytes.Buffer
}

func (r *recorder) ReadByte() (byte, error) {
	b, err := r.source.ReadByte()
	if err == nil {
		r.raw.WriteByte(b)
	}
	return b, err
}

func (r *recorder) take(n int) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(r.source, buf); err != nil {
		return nil, err
	}
	r.raw.Write(buf)
	return buf, nil
}

// ReadHandshake reads no more than the handshake itself from the reader.
func ReadHandshake(source *bufio.Reader) (Handshake, error) {
	first, err := source.Peek(1)
	if err != nil {
		return Handshake{}, err
	}
	if first[0] == 0xFE || first[0] == 0x02 {
		return Handshake{Legacy: true, Status: first[0] == 0xFE}, nil
	}
	in := &recorder{source: source}
	size, err := readVarInt(in)
	if err != nil {
		return Handshake{}, err
	}
	if size < 5 || size > maxHandshake {
		return Handshake{}, ErrNotMinecraft
	}
	packet, err := in.take(int(size))
	if err != nil {
		return Handshake{}, err
	}
	body := bytes.NewReader(packet)
	id, idErr := readVarInt(body)
	protocol, protocolErr := readVarInt(body)
	host, hostErr := readString(body, maxHandshake)
	var port [2]byte
	_, portErr := io.ReadFull(body, port[:])
	next, nextErr := readVarInt(body)
	if errors.Join(idErr, protocolErr, hostErr, portErr, nextErr) != nil || id != 0 || next < 1 || next > 3 || body.Len() != 0 {
		return Handshake{}, ErrNotMinecraft
	}
	return Handshake{Host: plainHost(host), Protocol: protocol, Status: next == minecraftStatus, Raw: in.raw.Bytes()}, nil
}

// plainHost drops what mod loaders append and the dot of an SRV record.
func plainHost(host string) string {
	host, _, _ = strings.Cut(host, "\x00")
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
}

// Refuse answers a client with a message in place of a server.
func Refuse(conn net.Conn, source *bufio.Reader, hello Handshake, message string) error {
	if hello.Legacy {
		return refuseLegacy(conn, hello.Status, message)
	}
	if !hello.Status {
		text, _ := json.Marshal(map[string]string{"text": message})
		return writePacket(conn, 0, appendString(nil, string(text)))
	}
	if _, err := readPacket(source, 16); err != nil {
		return err
	}
	status, _ := json.Marshal(map[string]any{
		"version":     map[string]any{"name": "Portlyn", "protocol": hello.Protocol},
		"players":     map[string]any{"max": 0, "online": 0},
		"description": map[string]string{"text": message},
	})
	if err := writePacket(conn, 0, appendString(nil, string(status))); err != nil {
		return err
	}
	ping, err := readPacket(source, 16)
	if err != nil || len(ping) != 9 || ping[0] != 1 {
		return err
	}
	return writePacket(conn, 1, ping[1:])
}

func refuseLegacy(conn net.Conn, status bool, message string) error {
	if status {
		message = strings.Join([]string{"\u00a71", "127", "Portlyn", message, "0", "0"}, "\x00")
	}
	text := utf16.Encode([]rune(message))
	out := binary.BigEndian.AppendUint16([]byte{0xFF}, uint16(len(text)))
	for _, unit := range text {
		out = binary.BigEndian.AppendUint16(out, unit)
	}
	_, err := conn.Write(out)
	return err
}

func askMinecraft(conn net.Conn) (Info, error) {
	hello := binary.AppendUvarint(nil, 47)
	hello = appendString(hello, "localhost")
	hello = binary.BigEndian.AppendUint16(hello, 25565)
	hello = append(hello, minecraftStatus)
	if err := writePacket(conn, 0, hello); err != nil {
		return Info{}, err
	}
	if err := writePacket(conn, 0, nil); err != nil {
		return Info{}, err
	}
	packet, err := readPacket(bufio.NewReader(conn), maxStatusAnswer)
	if err != nil {
		return Info{}, err
	}
	body := bytes.NewReader(packet)
	if id, err := readVarInt(body); err != nil || id != 0 {
		return Info{}, errAnswer
	}
	text, err := readString(body, maxStatusAnswer)
	if err != nil {
		return Info{}, errAnswer
	}
	var status struct {
		Version struct {
			Name string `json:"name"`
		} `json:"version"`
		Players struct {
			Max    int `json:"max"`
			Online int `json:"online"`
		} `json:"players"`
	}
	if err := json.Unmarshal([]byte(text), &status); err != nil {
		return Info{}, errAnswer
	}
	return Info{Players: status.Players.Online, MaxPlayers: status.Players.Max, Version: status.Version.Name}, nil
}

func readVarInt(source io.ByteReader) (int32, error) {
	var value uint32
	for shift := 0; shift < 35; shift += 7 {
		b, err := source.ReadByte()
		if err != nil {
			return 0, err
		}
		value |= uint32(b&0x7F) << shift
		if b&0x80 == 0 {
			return int32(value), nil
		}
	}
	return 0, ErrNotMinecraft
}

func readString(source *bytes.Reader, limit int) (string, error) {
	size, err := readVarInt(source)
	if err != nil {
		return "", err
	}
	if size < 0 || int(size) > limit || int(size) > source.Len() {
		return "", ErrNotMinecraft
	}
	buf := make([]byte, size)
	_, err = io.ReadFull(source, buf)
	return string(buf), err
}

func readPacket(source *bufio.Reader, limit int) ([]byte, error) {
	size, err := readVarInt(source)
	if err != nil {
		return nil, err
	}
	if size < 1 || int(size) > limit {
		return nil, ErrNotMinecraft
	}
	packet := make([]byte, size)
	_, err = io.ReadFull(source, packet)
	return packet, err
}

func writePacket(out io.Writer, id byte, body []byte) error {
	packet := binary.AppendUvarint(nil, uint64(len(body)+1))
	packet = append(packet, id)
	_, err := out.Write(append(packet, body...))
	return err
}

func appendString(out []byte, value string) []byte {
	out = binary.AppendUvarint(out, uint64(len(value)))
	return append(out, value...)
}
