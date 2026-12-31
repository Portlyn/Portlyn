package portforward

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"portlyn/internal/domain"
)

const (
	publishTimeout  = time.Second
	publishAttempts = 3
)

// publication is what is known about a port of the container on the outside.
// A port that never answers nor refuses is left alone after some attempts.
type publication struct {
	known, open bool
	attempts    int
}

// dockerCheck finds ports that Compose does not publish. The host refuses
// connections to those, for all others something listens there.
type dockerCheck struct {
	busy    sync.Mutex
	running atomic.Bool
	token   []byte
}

func newDockerCheck() dockerCheck {
	token := make([]byte, 16)
	_, _ = rand.Read(token)
	return dockerCheck{token: token}
}

// Gateway is the Docker host as the container sees it. Visitors that arrive
// from there hide behind it.
func (m *Manager) Gateway() netip.Addr { return m.opts.Gateway }

func (m *Manager) isOwnConnection(source netip.Addr) bool {
	return m.docker.running.Load() && source == m.opts.Gateway
}

func (d *dockerCheck) isProbe(packet []byte) bool {
	return d.running.Load() && bytes.Equal(packet, d.token)
}

// checkPublished needs the lock of the manager.
func (m *Manager) checkPublished() {
	if !m.opts.Gateway.IsValid() {
		return
	}
	d := &m.docker
	type task struct {
		target *runner
		at     endpoint
	}
	var tasks []task
	for _, target := range m.runners {
		for _, at := range target.unsettled() {
			tasks = append(tasks, task{target, at})
		}
	}
	if len(tasks) == 0 || !d.busy.TryLock() {
		return
	}
	d.running.Store(true)
	go func() {
		defer d.busy.Unlock()
		defer d.running.Store(false)
		slots := make(chan struct{}, 16)
		var wait sync.WaitGroup
		for _, item := range tasks {
			slots <- struct{}{}
			wait.Go(func() {
				defer func() { <-slots }()
				open, known := m.reachesFromOutside(item.at.protocol, item.target.key.listenPort+item.at.offset)
				item.target.settle(item.at, open, known)
			})
		}
		wait.Wait()
	}()
}

func (r *runner) unsettled() []endpoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []endpoint
	for _, protocol := range (domain.PortForward{Protocol: r.key.protocol}).Protocols() {
		for offset := range r.key.portCount {
			at := endpoint{protocol, offset}
			state := r.published[at]
			if r.listenErrs[at] == "" && !state.open && (state.known || state.attempts < publishAttempts) {
				out = append(out, at)
			}
		}
	}
	return out
}

func (r *runner) settle(at endpoint, open, known bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	state := r.published[at]
	state.attempts++
	if known {
		state.known, state.open = true, open
	}
	r.published[at] = state
}

func (m *Manager) reachesFromOutside(protocol string, port int) (open, known bool) {
	ctx, cancel := context.WithTimeout(context.Background(), publishTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, protocol, netip.AddrPortFrom(m.opts.Gateway, uint16(port)).String())
	if err != nil {
		return false, errors.Is(err, syscall.ECONNREFUSED)
	}
	defer conn.Close()
	if protocol == domain.PortProtocolTCP {
		return true, true
	}
	_ = conn.SetDeadline(time.Now().Add(publishTimeout))
	if _, err := conn.Write(m.docker.token); err != nil {
		return false, errors.Is(err, syscall.ECONNREFUSED)
	}
	_, err = conn.Read(make([]byte, 1))
	return false, errors.Is(err, syscall.ECONNREFUSED)
}

func publishLine(first, count int, protocol string) string {
	ports := strconv.Itoa(first)
	if count > 1 {
		ports = fmt.Sprintf("%d-%d", first, first+count-1)
	}
	if protocol == domain.PortProtocolUDP {
		return ports + ":" + ports + "/udp"
	}
	return ports + ":" + ports
}
