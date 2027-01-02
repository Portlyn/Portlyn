package portforward

import (
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"sync/atomic"
	"time"

	"portlyn/internal/limits"
)

// A page cannot choose between IPv4 and IPv6 for a request. WebRTC can: it is
// told to use this port as a TURN server under a literal address and sends a
// ticket as the user name. So the page allows the second address of a guest,
// over the same way the game will take. There is no TURN service behind it.
const (
	stunBinding       = 0x0001
	stunBindingError  = 0x0111
	turnAllocate      = 0x0003
	turnAllocateError = 0x0113
	stunCookie        = 0x2112A442
	stunHeader        = 20
	maxStunBody       = 1024

	stunUsername = 0x0006
	stunError    = 0x0009
	stunRealm    = 0x0014
	stunNonce    = 0x0015

	ticketTimeout = 5 * time.Second
)

type TicketHandler func(ticket string, addr netip.Addr)

type ticketDesk struct {
	handler *atomic.Pointer[TicketHandler]
	waiting *budget
	working chan struct{}
}

func newTicketDesk() ticketDesk {
	return ticketDesk{
		handler: &atomic.Pointer[TicketHandler]{},
		waiting: &budget{total: 128, perSource: 4},
		working: make(chan struct{}, 16),
	}
}

// OnTicket sets who checks the tickets of guests.
func (m *Manager) OnTicket(handler TicketHandler) {
	m.tickets.handler.Store(&handler)
}

func (d *ticketDesk) hand(ticket string, addr netip.Addr) {
	handler := d.handler.Load()
	if handler == nil {
		return
	}
	select {
	case d.working <- struct{}{}:
		go func() {
			defer func() { <-d.working }()
			(*handler)(ticket, addr)
		}()
	default:
	}
}

func (r *runner) takesTickets() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.joinOnly
}

// screen picks packets for the hub out of the traffic of a UDP port.
func (r *runner) screen(packet []byte, source netip.Addr) ([]byte, bool) {
	if r.manager.docker.isProbe(packet) {
		return nil, true
	}
	if !r.takesTickets() {
		return nil, false
	}
	reply, ticket, ok := answerTurn(packet)
	if ok && ticket != "" {
		r.manager.tickets.hand(ticket, source)
	}
	return reply, ok
}

// turnAway closes a refused connection, after a look for a ticket when guests
// may join this port.
func (r *runner) turnAway(conn net.Conn, addr netip.Addr, reason limits.Reason) {
	desk := &r.manager.tickets
	if reason != limits.NetworkNotAllowed || !r.takesTickets() || !desk.waiting.take(addr) {
		_ = conn.Close()
		r.refused(reason, addr)
		return
	}
	go func() {
		defer conn.Close()
		defer desk.waiting.give(addr)
		_ = conn.SetDeadline(time.Now().Add(ticketTimeout))
		if !desk.serve(conn, conn, addr) {
			r.refused(reason, addr)
		}
	}()
}

// serve reports whether the client spoke TURN.
func (d *ticketDesk) serve(source io.Reader, conn net.Conn, addr netip.Addr) bool {
	for range 2 {
		packet := make([]byte, stunHeader, stunHeader+maxStunBody)
		if _, err := io.ReadFull(source, packet[:1]); err != nil || packet[0] != 0 {
			return false
		}
		if _, err := io.ReadFull(source, packet[1:]); err != nil {
			return false
		}
		size := int(binary.BigEndian.Uint16(packet[2:]))
		if size > maxStunBody || binary.BigEndian.Uint32(packet[4:]) != stunCookie {
			return false
		}
		packet = packet[:stunHeader+size]
		if _, err := io.ReadFull(source, packet[stunHeader:]); err != nil {
			return false
		}
		reply, ticket, ok := answerTurn(packet)
		if !ok {
			return false
		}
		if ticket != "" {
			d.hand(ticket, addr)
		}
		if _, err := conn.Write(reply); err != nil || ticket != "" {
			return true
		}
	}
	return true
}

// answerTurn asks for a name first and refuses afterwards. Browsers ask for
// their own address at the same port and wait for some answer.
func answerTurn(packet []byte) (reply []byte, ticket string, ok bool) {
	if len(packet) < stunHeader || len(packet) > stunHeader+maxStunBody ||
		binary.BigEndian.Uint32(packet[4:]) != stunCookie ||
		int(binary.BigEndian.Uint16(packet[2:])) != len(packet)-stunHeader {
		return nil, "", false
	}
	switch binary.BigEndian.Uint16(packet) {
	case turnAllocate:
	case stunBinding:
		return stunMessage(stunBindingError, packet, stunAttribute(nil, stunError, []byte{0, 0, 4, 0})), "", true
	default:
		return nil, "", false
	}
	for rest := packet[stunHeader:]; len(rest) >= 4; {
		kind, size := binary.BigEndian.Uint16(rest), int(binary.BigEndian.Uint16(rest[2:]))
		if size > len(rest)-4 {
			return nil, "", false
		}
		if kind == stunUsername {
			ticket = string(rest[4 : 4+size])
		}
		rest = rest[min(4+(size+3)/4*4, len(rest)):]
	}
	var body []byte
	if ticket == "" {
		body = stunAttribute(nil, stunError, []byte{0, 0, 4, 1})
		body = stunAttribute(body, stunRealm, []byte("join"))
		body = stunAttribute(body, stunNonce, []byte("join"))
	} else {
		body = stunAttribute(nil, stunError, []byte{0, 0, 4, 3})
	}
	return stunMessage(turnAllocateError, packet, body), ticket, true
}

func stunMessage(kind uint16, request, body []byte) []byte {
	out := binary.BigEndian.AppendUint16(nil, kind)
	out = binary.BigEndian.AppendUint16(out, uint16(len(body)))
	out = append(out, request[4:stunHeader]...)
	return append(out, body...)
}

func stunAttribute(out []byte, kind uint16, value []byte) []byte {
	out = binary.BigEndian.AppendUint16(out, kind)
	out = binary.BigEndian.AppendUint16(out, uint16(len(value)))
	return append(out, value...)
}
