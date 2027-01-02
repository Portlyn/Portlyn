package portforward

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/limits"
)

type fakeGrants struct{ items []domain.PortGrant }

func (f *fakeGrants) list(context.Context) ([]domain.PortGrant, error) { return f.items, nil }

func grantTo(network string, until *time.Time) []domain.PortGrant {
	return []domain.PortGrant{{PortForwardID: 1, Network: netip.MustParsePrefix(network), Until: until}}
}

func joinPort(t *testing.T) domain.PortForward {
	item := forward(freePort(t), lineEcho(t))
	item.JoinRequired = true
	return item
}

func TestOnlyGuestsReachAPortWithALink(t *testing.T) {
	item, guests := joinPort(t), &fakeGrants{}
	m, _ := start(t, Options{Grants: guests.list}, item)
	reaches := func() bool {
		_, got, err := say(item.ListenPort, "hello")
		return err == nil && got == "hello"
	}
	sync := func(items []domain.PortGrant) {
		guests.items = items
		if err := m.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if reaches() {
		t.Fatal("the port is open although nobody joined")
	}
	waitForStatus(t, m, func(status Status) bool {
		return status.Denied == 1 && status.LastDenied.Reason == "network_not_allowed"
	})

	sync(grantTo("127.0.0.1/32", nil))
	conn, got, err := say(item.ListenPort, "hello")
	if err != nil || got != "hello" {
		t.Fatalf("a guest got %q, %v", got, err)
	}
	if !m.Allows(1, netip.MustParseAddr("127.0.0.1")) || m.Allows(1, netip.MustParseAddr("127.0.0.2")) || m.Allows(2, netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("Allows disagrees with the port")
	}

	sync(nil)
	if _, err := conn.Read(make([]byte, 1)); err == nil || reaches() {
		t.Fatal("a removed guest stays connected")
	}

	soon := time.Now().Add(100 * time.Millisecond)
	sync(grantTo("127.0.0.1/32", &soon))
	if !reaches() {
		t.Fatal("not allowed before the end")
	}
	time.Sleep(time.Until(soon) + 10*time.Millisecond)
	if reaches() {
		t.Fatal("allowed after the end, without a sync")
	}
}

func TestGuestsPassTheAllowlistButNotTheBlocklist(t *testing.T) {
	item := forward(freePort(t), lineEcho(t))
	item.IPAllowlist = domain.JSONStringSlice{"192.0.2.0/24"}
	guests := &fakeGrants{items: grantTo("127.0.0.1/32", nil)}
	m, source := start(t, Options{Grants: guests.list}, item)
	if _, got, err := say(item.ListenPort, "hello"); err != nil || got != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
	item.IPBlocklist = domain.JSONStringSlice{"127.0.0.0/8"}
	source.set(item)
	_ = m.Sync(context.Background())
	if _, got, err := say(item.ListenPort, "hello"); err == nil {
		t.Fatalf("blocked guest got %q", got)
	}
}

type fakeNetworks map[uint]string

func (f fakeNetworks) Contains(id uint, addr netip.Addr) bool { return f[id] == addr.String() }

func TestNamedNetworksMeetGuests(t *testing.T) {
	const home, elsewhere, nobody = "network:1", "network:2", "network:3"
	guest := grantTo("127.0.0.1/32", nil)
	for name, tc := range map[string]struct {
		allow, block []string
		joinRequired bool
		grants       []domain.PortGrant
		want         bool
	}{
		"in the allowed network":                    {allow: []string{home}, want: true},
		"in the allowed network of a closed port":   {allow: []string{home}, joinRequired: true, want: true},
		"not in the allowed network":                {allow: []string{elsewhere}},
		"a network without an address":              {allow: []string{nobody}},
		"a guest who is not in the allowed network": {allow: []string{elsewhere}, grants: guest, want: true},
		"a guest of a closed port":                  {allow: []string{nobody}, joinRequired: true, grants: guest, want: true},
		"somebody who did not join":                 {allow: []string{nobody}, joinRequired: true},
		"a guest in a blocked network":              {block: []string{home}, joinRequired: true, grants: guest},
	} {
		t.Run(name, func(t *testing.T) {
			item := forward(freePort(t), lineEcho(t))
			item.IPAllowlist, item.IPBlocklist, item.JoinRequired = tc.allow, tc.block, tc.joinRequired
			guests := &fakeGrants{items: tc.grants}
			start(t, Options{Grants: guests.list, Limits: limits.Checker{Networks: fakeNetworks{1: "127.0.0.1", 2: "192.0.2.1"}}}, item)
			if _, got, err := say(item.ListenPort, "hello"); (err == nil && got == "hello") != tc.want {
				t.Fatalf("got %q, %v", got, err)
			}
		})
	}
}

func allocate(username string) []byte {
	var body []byte
	body = stunAttribute(body, 0x0019, []byte{17, 0, 0, 0})
	if username != "" {
		padded := username + strings.Repeat("\x00", (4-len(username)%4)%4)
		body = stunAttribute(body, stunUsername, []byte(padded))
		binary.BigEndian.PutUint16(body[10:], uint16(len(username)))
	}
	out := binary.BigEndian.AppendUint16(nil, turnAllocate)
	out = binary.BigEndian.AppendUint16(out, uint16(len(body)))
	out = binary.BigEndian.AppendUint32(out, stunCookie)
	out = append(out, "transaction1"...)
	return append(out, body...)
}

type shownTicket struct {
	ticket string
	addr   netip.Addr
}

func showTicket(t *testing.T, m *Manager, network string, port int) shownTicket {
	t.Helper()
	shown := make(chan shownTicket, 1)
	m.OnTicket(func(ticket string, addr netip.Addr) { shown <- shownTicket{ticket, addr} })
	conn, err := net.Dial(network, net.JoinHostPort("127.0.0.1", itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 512)
	for _, step := range []struct {
		username string
		code     []byte
	}{{"", []byte{4, 1}}, {"ticket-7", []byte{4, 3}}} {
		if _, err := conn.Write(allocate(step.username)); err != nil {
			t.Fatal(err)
		}
		n, err := conn.Read(buf)
		if err != nil || n < 28 || !bytes.Equal(buf[8:20], []byte("transaction1")) || !bytes.Equal(buf[26:28], step.code) {
			t.Fatalf("%s: answer %x, %v", network, buf[:n], err)
		}
	}
	select {
	case got := <-shown:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("the ticket was lost")
		return shownTicket{}
	}
}

func TestTicketsOverTheGamePort(t *testing.T) {
	want := shownTicket{"ticket-7", netip.MustParseAddr("127.0.0.1")}
	for _, network := range []string{"tcp", "udp"} {
		item := joinPort(t)
		item.Protocol = network
		m, _ := start(t, Options{}, item)
		if got := showTicket(t, m, network, item.ListenPort); got != want {
			t.Errorf("%s: got %+v", network, got)
		}
		if status := m.Status(1); status.Denied != 0 {
			t.Errorf("%s: a ticket counts as refused", network)
		}
	}
}

func TestBrowsersAskingForTheirAddressAreNotRefused(t *testing.T) {
	item := joinPort(t)
	item.Protocol = "udp"
	m, _ := start(t, Options{}, item)
	conn, err := net.Dial("udp", net.JoinHostPort("127.0.0.1", itoa(item.ListenPort)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = conn.Write(stunMessage(stunBinding, allocate(""), nil))
	buf := make([]byte, 64)
	if n, err := conn.Read(buf); err != nil || n != 28 || binary.BigEndian.Uint16(buf) != stunBindingError {
		t.Fatalf("answer %x, %v", buf[:n], err)
	}
	if status := m.Status(1); status.Denied != 0 {
		t.Fatal("counts as refused")
	}
}

func TestTicketsNeedAPortForGuests(t *testing.T) {
	item := forward(freePort(t), lineEcho(t))
	item.IPAllowlist = domain.JSONStringSlice{"192.0.2.1"}
	m, _ := start(t, Options{}, item)
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(item.ListenPort)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = conn.Write(allocate(""))
	if n, _ := conn.Read(make([]byte, 64)); n != 0 {
		t.Fatal("a port without guests answers")
	}
	waitForStatus(t, m, func(status Status) bool { return status.Denied == 1 })
}

func TestStrangersCannotHoldTicketConnections(t *testing.T) {
	item := joinPort(t)
	m, _ := start(t, Options{}, item)
	for range 6 {
		conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(item.ListenPort)))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
	}
	waitForStatus(t, m, func(status Status) bool { return status.Denied == 2 })
}

func FuzzAnswerTurn(f *testing.F) {
	f.Add(allocate(""))
	f.Add(allocate("ticket-7"))
	f.Fuzz(func(t *testing.T, packet []byte) {
		if reply, _, ok := answerTurn(packet); ok && len(reply) > 3*len(packet) {
			t.Fatalf("%d bytes answer %d", len(reply), len(packet))
		}
	})
}
