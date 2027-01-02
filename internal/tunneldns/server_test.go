package tunneldns

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type recorder struct {
	dns.ResponseWriter
	from net.Addr
	msg  *dns.Msg
}

func (r *recorder) RemoteAddr() net.Addr        { return r.from }
func (r *recorder) WriteMsg(msg *dns.Msg) error { r.msg = msg; return nil }

func query(server *Server, name string, qtype uint16) *dns.Msg {
	w := &recorder{from: &net.UDPAddr{IP: net.IPv4(10, 42, 0, 7), Port: 4000}}
	server.ServeDNS(w, new(dns.Msg).SetQuestion(name, qtype))
	return w.msg
}

func upstream(t *testing.T, handle dns.HandlerFunc) string {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &dns.Server{PacketConn: conn, Handler: handle}
	go func() { _ = server.ActivateAndServe() }()
	t.Cleanup(func() { _ = conn.Close() })
	return conn.LocalAddr().String()
}

func newServer(settings *Settings) *Server {
	return New(Options{
		Load: func(context.Context) (Settings, error) { return *settings, nil },
		Dial: (&net.Dialer{}).DialContext,
	})
}

func TestOwnNamesLeadIntoTheTunnel(t *testing.T) {
	var asked atomic.Int32
	other := upstream(t, func(w dns.ResponseWriter, req *dns.Msg) {
		asked.Add(1)
		answer := new(dns.Msg).SetReply(req)
		record, _ := dns.NewRR(req.Question[0].Name + " 300 IN A 192.0.2.9")
		answer.Answer = []dns.RR{record}
		_ = w.WriteMsg(answer)
	})
	server := newServer(&Settings{Enabled: true, Address: netip.MustParseAddr("10.42.0.1"), Names: []string{"wiki.example.com", "*.apps.example.com"}, Upstreams: []string{"127.0.0.1:1", other}})

	for name, want := range map[string]string{
		"wiki.example.com.":     "10.42.0.1",
		"WIKI.example.com.":     "10.42.0.1",
		"a.apps.example.com.":   "10.42.0.1",
		"a.b.apps.example.com.": "192.0.2.9",
		"apps.example.com.":     "192.0.2.9",
		"example.org.":          "192.0.2.9",
	} {
		answer := query(server, name, dns.TypeA)
		if len(answer.Answer) != 1 || answer.Answer[0].(*dns.A).A.String() != want {
			t.Errorf("%s got %v, want %s", name, answer.Answer, want)
		}
	}
	before := asked.Load()
	for _, qtype := range []uint16{dns.TypeAAAA, dns.TypeHTTPS} {
		if answer := query(server, "wiki.example.com.", qtype); answer.Rcode != dns.RcodeSuccess || len(answer.Answer) != 0 {
			t.Errorf("type %d got %v", qtype, answer)
		}
	}
	if answer := query(server, "EXAMPLE.org.", dns.TypeA); len(answer.Answer) != 1 || asked.Load() != before {
		t.Error("the second question did not come from the cache")
	}
	server.cache.now = func() time.Time { return time.Now().Add(6 * time.Minute) }
	if query(server, "example.org.", dns.TypeA); asked.Load() != before+1 {
		t.Error("an expired answer was used")
	}
}

func TestNothingIsAnsweredWhileTurnedOff(t *testing.T) {
	server := newServer(&Settings{Address: netip.MustParseAddr("10.42.0.1"), Names: []string{"wiki.example.com"}})
	if answer := query(server, "wiki.example.com.", dns.TypeA); answer.Rcode != dns.RcodeRefused {
		t.Fatalf("got %v", answer)
	}
}

func TestOneDeviceCannotUseUpAllQuestions(t *testing.T) {
	server := newServer(&Settings{})
	busy, other := &net.UDPAddr{IP: net.IPv4(10, 42, 0, 7), Port: 1}, &net.UDPAddr{IP: net.IPv4(10, 42, 0, 8), Port: 1}
	for range maxPerDevice {
		if !server.enter(busy) {
			t.Fatal("refused below the limit")
		}
	}
	if server.enter(busy) || !server.enter(other) {
		t.Fatal("the limit does not count per device")
	}
	server.leave(busy)
	if !server.enter(busy) {
		t.Fatal("a finished question still counts")
	}
}

func TestLargeAnswersAreCutForUDP(t *testing.T) {
	big := upstream(t, func(w dns.ResponseWriter, req *dns.Msg) {
		answer := new(dns.Msg).SetReply(req)
		for range 20 {
			answer.Answer = append(answer.Answer, &dns.TXT{Hdr: dns.RR_Header{Name: req.Question[0].Name, Rrtype: dns.TypeTXT, Class: dns.ClassINET, Ttl: 60}, Txt: []string{strings.Repeat("x", 100)}})
		}
		_ = w.WriteMsg(answer)
	})
	server := newServer(&Settings{Enabled: true, Upstreams: []string{big}})
	if answer := query(server, "big.example.org.", dns.TypeTXT); !answer.Truncated || answer.Len() > dns.MinMsgSize {
		t.Fatalf("truncated %v, %d bytes", answer.Truncated, answer.Len())
	}
}

func TestCacheStaysSmall(t *testing.T) {
	c := cache{items: map[cacheKey]cached{}, now: time.Now}
	record, _ := dns.NewRR("a.example. 60 IN A 192.0.2.1")
	msg := &dns.Msg{Answer: []dns.RR{record}}
	for i := range cacheSize + 10 {
		c.put(cacheKey{name: string(rune(i))}, msg)
	}
	if len(c.items) != cacheSize {
		t.Fatalf("%d entries", len(c.items))
	}
}
