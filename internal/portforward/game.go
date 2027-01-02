package portforward

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/games"
	"portlyn/internal/relay"
)

const (
	gameStatusAge  = 15 * time.Second
	gameAskTimeout = 6 * time.Second
)

// GameStatus is what a game server answered. Without a protocol to ask it by,
// only Online is known.
type GameStatus struct {
	Online bool `json:"online"`
	games.Info
}

type gameProbe struct {
	mu     sync.Mutex
	game   string
	last   *GameStatus
	asked  time.Time
	asking chan struct{}
}

func (p *gameProbe) set(game string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.game != game {
		p.game, p.last, p.asked = game, nil, time.Time{}
	}
}

// Games asks the game servers behind these ports, all at once and not more
// often than needed. What takes longer than the context is there next time.
func (m *Manager) Games(ctx context.Context, ids []uint) map[uint]*GameStatus {
	m.mu.RLock()
	current := make(map[uint]*runner, len(ids))
	for _, id := range ids {
		if item := m.runners[id]; item != nil {
			current[id] = item
		}
	}
	m.mu.RUnlock()

	waits := make([]<-chan struct{}, 0, len(current))
	for _, item := range current {
		if wait := item.askGame(); wait != nil {
			waits = append(waits, wait)
		}
	}
	for _, wait := range waits {
		select {
		case <-wait:
		case <-ctx.Done():
		}
	}
	out := make(map[uint]*GameStatus, len(current))
	for id, item := range current {
		item.game.mu.Lock()
		if item.game.last != nil {
			out[id] = item.game.last
		}
		item.game.mu.Unlock()
	}
	return out
}

// askGame returns a channel that is closed when the answer is there, or nil
// when there is nothing to wait for.
func (r *runner) askGame() <-chan struct{} {
	probe := &r.game
	probe.mu.Lock()
	defer probe.mu.Unlock()
	if probe.asking != nil {
		return probe.asking
	}
	game, known := games.Find(probe.game)
	if !known || time.Since(probe.asked) < gameStatusAge {
		return nil
	}
	offsets := game.QueryOffsets(r.key.protocol, r.key.listenPort, r.key.portCount)
	connectOnly := len(offsets) == 0 && game.Query == "" && r.key.protocol != domain.PortProtocolUDP
	if len(offsets) == 0 && !connectOnly {
		return nil
	}
	done := make(chan struct{})
	probe.asking = done
	go func() {
		status := &GameStatus{}
		if connectOnly {
			status.Online = r.connects()
		} else {
			status = r.query(game, offsets)
		}
		probe.mu.Lock()
		defer probe.mu.Unlock()
		if probe.game == game.ID {
			probe.last, probe.asked = status, time.Now()
		}
		probe.asking = nil
		close(done)
	}()
	return done
}

func (r *runner) query(game games.Game, offsets []int) *GameStatus {
	ctx, cancel := context.WithTimeout(context.Background(), gameAskTimeout)
	defer cancel()
	answers := make(chan *games.Info, len(offsets))
	for _, offset := range offsets {
		go func() {
			conn, err := r.dial(ctx, game.QueryNetwork(), offset)
			if err != nil {
				answers <- nil
				return
			}
			defer conn.Close()
			if r.key.proxyProtocol > 0 && game.QueryNetwork() == domain.PortProtocolTCP {
				own := netip.MustParseAddrPort("127.0.0.1:1024")
				if _, err := conn.Write(relay.ProxyHeader(r.key.proxyProtocol, own, own)); err != nil {
					answers <- nil
					return
				}
			}
			info, err := game.Ask(ctx, conn)
			if err != nil {
				answers <- nil
				return
			}
			answers <- &info
		}()
	}
	for range offsets {
		if info := <-answers; info != nil {
			return &GameStatus{Online: true, Info: *info}
		}
	}
	return &GameStatus{}
}

func (r *runner) connects() bool {
	ctx, cancel := context.WithTimeout(context.Background(), gameAskTimeout)
	defer cancel()
	conn, err := r.dial(ctx, "tcp", 0)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// missingLines needs the lock. Neighbouring ports share a line.
func (r *runner) missingLines() []string {
	var out []string
	for _, protocol := range (domain.PortForward{Protocol: r.key.protocol}).Protocols() {
		var offsets []int
		for at, state := range r.published {
			if at.protocol == protocol && state.known && !state.open {
				offsets = append(offsets, at.offset)
			}
		}
		slices.Sort(offsets)
		for len(offsets) > 0 {
			run := 1
			for run < len(offsets) && offsets[run] == offsets[0]+run {
				run++
			}
			out = append(out, publishLine(r.key.listenPort+offsets[0], run, protocol))
			offsets = offsets[run:]
		}
	}
	return out
}
