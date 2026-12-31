// Package tunneldns answers the names of the own services with the address of
// the hub inside the tunnel and passes all other questions on.
package tunneldns

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const (
	ownTTL          = 30
	settingsMaxAge  = 5 * time.Second
	upstreamTimeout = 2 * time.Second
	maxPending      = 256
	maxPerDevice    = 32
	maxUDPSize      = 1232
)

type Settings struct {
	Enabled bool
	Address netip.Addr
	// Names are host names, a wildcard starts with "*.".
	Names []string
	// Upstreams are tried one after the other.
	Upstreams []string
}

type Options struct {
	Load   func(context.Context) (Settings, error)
	Dial   func(ctx context.Context, network, address string) (net.Conn, error)
	Logger *slog.Logger
}

type Server struct {
	options Options
	cache   cache

	mu       sync.Mutex
	settings Settings
	names    map[string]bool
	loadedAt time.Time

	pendingMu sync.Mutex
	pending   map[string]int
	total     int
}

func New(options Options) *Server {
	return &Server{options: options, cache: cache{items: map[cacheKey]cached{}, now: time.Now}, pending: map[string]int{}}
}

func (s *Server) ServeUDP(conn net.PacketConn) {
	s.report((&dns.Server{PacketConn: conn, Handler: s}).ActivateAndServe())
}

func (s *Server) ServeTCP(listener net.Listener) {
	s.report((&dns.Server{Listener: listener, Handler: s, MaxTCPQueries: 100}).ActivateAndServe())
}

func (s *Server) report(err error) {
	if err != nil && s.options.Logger != nil {
		s.options.Logger.Debug("tunnel dns stopped", "error", err)
	}
}

func (s *Server) ServeDNS(w dns.ResponseWriter, req *dns.Msg) {
	answer := s.answer(w.RemoteAddr(), req)
	answer.Id = req.Id
	if _, udp := w.RemoteAddr().(*net.UDPAddr); udp {
		size := dns.MinMsgSize
		if opt := req.IsEdns0(); opt != nil {
			size = min(max(int(opt.UDPSize()), dns.MinMsgSize), maxUDPSize)
		}
		answer.Truncate(size)
	}
	_ = w.WriteMsg(answer)
}

func (s *Server) answer(from net.Addr, req *dns.Msg) *dns.Msg {
	fail := func(code int) *dns.Msg { return new(dns.Msg).SetRcode(req, code) }
	if req.Opcode != dns.OpcodeQuery || len(req.Question) != 1 || req.Question[0].Qclass != dns.ClassINET {
		return fail(dns.RcodeRefused)
	}
	question := req.Question[0]
	if question.Qtype == dns.TypeAXFR || question.Qtype == dns.TypeIXFR || question.Qtype == dns.TypeANY {
		return fail(dns.RcodeRefused)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*upstreamTimeout)
	defer cancel()
	settings, own, err := s.lookup(ctx, question.Name)
	if err != nil {
		return fail(dns.RcodeServerFailure)
	}
	if !settings.Enabled {
		return fail(dns.RcodeRefused)
	}
	if own {
		switch question.Qtype {
		case dns.TypeA:
			answer := new(dns.Msg).SetReply(req)
			answer.Answer = []dns.RR{&dns.A{
				Hdr: dns.RR_Header{Name: question.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: ownTTL},
				A:   settings.Address.AsSlice(),
			}}
			return answer
		case dns.TypeAAAA, dns.TypeHTTPS, dns.TypeSVCB:
			// An empty answer, otherwise the device goes around the tunnel.
			return new(dns.Msg).SetReply(req)
		}
	}
	key := keyOf(req)
	if hit := s.cache.get(key); hit != nil {
		hit.Question = req.Question
		return hit
	}
	if !s.enter(from) {
		return fail(dns.RcodeRefused)
	}
	defer s.leave(from)
	answer, err := s.ask(ctx, settings.Upstreams, req)
	if err != nil {
		return fail(dns.RcodeServerFailure)
	}
	s.cache.put(key, answer)
	return answer
}

func (s *Server) lookup(ctx context.Context, name string) (Settings, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.loadedAt.IsZero() || time.Since(s.loadedAt) > settingsMaxAge {
		settings, err := s.options.Load(ctx)
		if err != nil {
			return Settings{}, false, err
		}
		s.settings, s.loadedAt, s.names = settings, time.Now(), make(map[string]bool, len(settings.Names))
		for _, name := range settings.Names {
			s.names[strings.ToLower(strings.TrimSuffix(name, "."))] = true
		}
	}
	host := strings.ToLower(strings.TrimSuffix(name, "."))
	_, parent, _ := strings.Cut(host, ".")
	return s.settings, host != "" && (s.names[host] || s.names["*."+parent]), nil
}

func (s *Server) ask(ctx context.Context, upstreams []string, req *dns.Msg) (*dns.Msg, error) {
	problem := errors.New("no dns server")
	for _, upstream := range upstreams {
		answer, err := s.exchange(ctx, "udp", upstream, req)
		if err == nil && answer.Truncated {
			answer, err = s.exchange(ctx, "tcp", upstream, req)
		}
		if err == nil {
			return answer, nil
		}
		problem = err
	}
	return nil, problem
}

func (s *Server) exchange(ctx context.Context, network, upstream string, req *dns.Msg) (*dns.Msg, error) {
	ctx, cancel := context.WithTimeout(ctx, upstreamTimeout)
	defer cancel()
	conn, err := s.options.Dial(ctx, network, upstream)
	if err != nil {
		return nil, err
	}
	defer func() { _ = conn.Close() }()
	question := req.Copy()
	question.Id = dns.Id()
	client := &dns.Client{Net: network, Timeout: upstreamTimeout, UDPSize: dns.DefaultMsgSize}
	answer, _, err := client.ExchangeWithConnContext(ctx, question, &dns.Conn{Conn: conn, UDPSize: dns.DefaultMsgSize})
	if err != nil {
		return nil, err
	}
	if len(answer.Question) != 1 || !strings.EqualFold(answer.Question[0].Name, req.Question[0].Name) || answer.Question[0].Qtype != req.Question[0].Qtype {
		return nil, errors.New("answer to another question")
	}
	return answer, nil
}

func (s *Server) enter(from net.Addr) bool {
	device := hostOf(from)
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	if s.total >= maxPending || s.pending[device] >= maxPerDevice {
		return false
	}
	s.total++
	s.pending[device]++
	return true
}

func (s *Server) leave(from net.Addr) {
	device := hostOf(from)
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	s.total--
	if s.pending[device]--; s.pending[device] == 0 {
		delete(s.pending, device)
	}
}

func hostOf(addr net.Addr) string {
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return host
}
