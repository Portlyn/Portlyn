// Package games knows popular game servers: their ports and how to ask them
// who is playing.
package games

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"unicode"
)

const MinecraftJava = "minecraft-java"

const (
	queryMinecraft = "minecraft"
	queryBedrock   = "bedrock"
	queryA2S       = "a2s"
)

type Ports struct {
	Protocol string `json:"protocol"`
	First    int    `json:"first"`
	Count    int    `json:"count"`
}

type Game struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Ports []Ports `json:"ports"`
	Query string  `json:"query,omitempty"`
	// QueryPorts are tried in this order. Empty means the first port.
	QueryPorts []int `json:"query_ports,omitempty"`
	// PortOptional is true when players may leave the usual port out.
	PortOptional bool   `json:"port_optional"`
	Source       string `json:"-"`
}

//go:embed games.json
var raw []byte

var all, byID = load()

func load() ([]Game, map[string]Game) {
	var entries []struct {
		Game
		Source string `json:"source"`
	}
	if err := json.Unmarshal(raw, &entries); err != nil {
		panic("games.json: " + err.Error())
	}
	list, index := make([]Game, 0, len(entries)), make(map[string]Game, len(entries))
	for _, entry := range entries {
		item := entry.Game
		item.Source = entry.Source
		for i := range item.Ports {
			item.Ports[i].Count = max(item.Ports[i].Count, 1)
		}
		list, index[item.ID] = append(list, item), item
	}
	return list, index
}

func All() []Game { return all }

func Find(id string) (Game, bool) {
	item, ok := byID[id]
	return item, ok
}

func (g Game) FirstPort() int { return g.Ports[0].First }

// Beside is true for ports players never type, such as those for the server
// browser or files.
func (g Game) Beside(protocol string, first, count int) bool {
	ports, ok := g.portsLike(protocol, first, count)
	return ok && ports != g.Ports[0]
}

func (p Ports) contains(port int) bool { return port >= p.First && port < p.First+p.Count }

func overlap(a, b string) bool { return a == b || a == "tcp+udp" || b == "tcp+udp" }

// QueryNetwork is the protocol the players are asked for with, empty when the
// game has no known way.
func (g Game) QueryNetwork() string {
	switch g.Query {
	case "":
		return ""
	case queryMinecraft:
		return "tcp"
	default:
		return "udp"
	}
}

// QueryOffsets tells where inside a forward of this game the query is
// answered, counted from its first port. The forward may use other numbers
// than usual, so it is matched by its shape first.
func (g Game) QueryOffsets(protocol string, first, count int) []int {
	network := g.QueryNetwork()
	if network == "" || !overlap(protocol, network) {
		return nil
	}
	ports, ok := g.portsLike(protocol, first, count)
	if !ok {
		return nil
	}
	if len(g.QueryPorts) == 0 {
		return []int{0}
	}
	var out []int
	for _, port := range g.QueryPorts {
		if ports.contains(port) && port-ports.First < count {
			out = append(out, port-ports.First)
		}
	}
	return out
}

func (g Game) portsLike(protocol string, first, count int) (Ports, bool) {
	if len(g.Ports) == 1 {
		return g.Ports[0], true
	}
	var similar []Ports
	for _, ports := range g.Ports {
		if ports.Protocol != protocol || ports.Count != count {
			continue
		}
		if ports.First == first {
			return ports, true
		}
		similar = append(similar, ports)
	}
	if len(similar) != 1 {
		return Ports{}, false
	}
	return similar[0], true
}

// Info is what a game server says about itself.
type Info struct {
	Players    int    `json:"players"`
	MaxPlayers int    `json:"max_players"`
	Version    string `json:"version,omitempty"`
}

var errAnswer = errors.New("the game server gave an answer that makes no sense")

// Ask talks to a game server over a fresh connection. The context has to have
// a deadline.
func (g Game) Ask(ctx context.Context, conn net.Conn) (Info, error) {
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	var info Info
	var err error
	switch g.Query {
	case queryMinecraft:
		info, err = askMinecraft(conn)
	case queryBedrock:
		info, err = askBedrock(conn)
	case queryA2S:
		info, err = askA2S(conn)
	default:
		return Info{}, errors.New("this game cannot be asked")
	}
	if err != nil {
		return Info{}, err
	}
	if info.Players < 0 || info.MaxPlayers < 0 {
		return Info{}, errAnswer
	}
	info.Version = clean(info.Version, 40)
	return info, nil
}

// clean keeps text from a foreign server short and printable.
func clean(value string, limit int) string {
	value = strings.Map(func(r rune) rune {
		if r == unicode.ReplacementChar || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, value)
	runes := []rune(strings.TrimSpace(value))
	return string(runes[:min(len(runes), limit)])
}
