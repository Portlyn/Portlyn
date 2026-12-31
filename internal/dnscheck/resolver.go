// Package dnscheck finds out where a name leads and whether that is this hub.
package dnscheck

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/caddyserver/certmagic"
	"github.com/miekg/dns"
	"golang.org/x/sync/errgroup"
)

// ErrNoRecord means that the name exists nowhere or has no address.
var ErrNoRecord = errors.New("no record")

const (
	queryTimeout  = 2 * time.Second
	addressMaxAge = 20 * time.Second
	zoneMaxAge    = 10 * time.Minute
	maxAliases    = 8
	maxCached     = 1000
)

// Resolver asks the name servers of a domain directly. Resolvers in between
// remember for up to an hour that a name did not exist, and a local one may
// answer with addresses that only exist at home.
type Resolver struct {
	system systemResolver
	query  func(ctx context.Context, server netip.Addr, name string, kind uint16) (*dns.Msg, error)
	// apex returns the zone that a name is managed in.
	apex func(ctx context.Context, name string) (string, error)
	now  func() time.Time

	mu        sync.Mutex
	addresses map[string]cachedAddresses
	zones     map[string]cachedZone
}

type systemResolver interface {
	LookupNS(ctx context.Context, name string) ([]*net.NS, error)
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

type cachedAddresses struct {
	items []netip.Addr
	err   error
	until time.Time
}

type cachedZone struct {
	name    string
	servers []string
	until   time.Time
}

func NewResolver() *Resolver {
	return &Resolver{
		system:    net.DefaultResolver,
		query:     exchange,
		apex:      findApex,
		now:       time.Now,
		addresses: map[string]cachedAddresses{},
		zones:     map[string]cachedZone{},
	}
}

// findApex asks the resolver of the system. Many routers answer SERVFAIL for a
// name that does not exist, the zone is in the answer all the same.
func findApex(ctx context.Context, name string) (string, error) {
	var last error
	for candidate := dns.Fqdn(name); strings.Count(candidate, ".") > 1; _, candidate, _ = strings.Cut(candidate, ".") {
		question := new(dns.Msg).SetQuestion(candidate, dns.TypeSOA)
		for _, server := range certmagic.RecursiveNameservers(nil) {
			answer, _, err := (&dns.Client{Timeout: queryTimeout}).ExchangeContext(ctx, question, server)
			if err != nil {
				last = err
				continue
			}
			if zone := zoneIn(answer, name); zone != "" {
				return zone, nil
			}
			break
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	if last != nil {
		return "", last
	}
	return "", errors.New("no zone found for " + name)
}

func zoneIn(answer *dns.Msg, name string) string {
	for _, record := range slices.Concat(answer.Answer, answer.Ns) {
		if soa, ok := record.(*dns.SOA); ok && dns.IsSubDomain(soa.Hdr.Name, dns.Fqdn(name)) {
			return clean(soa.Hdr.Name)
		}
	}
	return ""
}

func exchange(ctx context.Context, server netip.Addr, name string, kind uint16) (*dns.Msg, error) {
	message := new(dns.Msg).SetQuestion(dns.Fqdn(name), kind)
	message.RecursionDesired = false
	message.SetEdns0(1232, false)
	target := net.JoinHostPort(server.String(), "53")
	answer, _, err := (&dns.Client{Timeout: queryTimeout}).ExchangeContext(ctx, message, target)
	if err == nil && answer.Truncated {
		answer, _, err = (&dns.Client{Net: "tcp", Timeout: queryTimeout}).ExchangeContext(ctx, message, target)
	}
	return answer, err
}

// Forget drops what is remembered about a name, after its records were changed.
func (r *Resolver) Forget(names ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, name := range names {
		delete(r.addresses, clean(name))
	}
}

// Addresses returns where a name leads. ErrNoRecord is a certain answer, every
// other error means that nobody could be asked.
func (r *Resolver) Addresses(ctx context.Context, name string) ([]netip.Addr, error) {
	name = clean(name)
	r.mu.Lock()
	known, ok := r.addresses[name]
	r.mu.Unlock()
	if ok && r.now().Before(known.until) {
		return known.items, known.err
	}
	items, err := r.resolve(ctx, name, 0)
	if err == nil || errors.Is(err, ErrNoRecord) {
		r.mu.Lock()
		if len(r.addresses) >= maxCached {
			clear(r.addresses)
		}
		r.addresses[name] = cachedAddresses{items: items, err: err, until: r.now().Add(addressMaxAge)}
		r.mu.Unlock()
	}
	return items, err
}

func (r *Resolver) resolve(ctx context.Context, name string, depth int) ([]netip.Addr, error) {
	if depth > maxAliases {
		return nil, ErrNoRecord
	}
	_, servers, err := r.Zone(ctx, name)
	if err == nil {
		for _, server := range r.serverAddresses(ctx, servers) {
			items, alias, err := r.askServer(ctx, server, name)
			switch {
			case errors.Is(err, ErrNoRecord):
				return nil, err
			case err != nil:
				continue
			case len(items) > 0:
				return items, nil
			default:
				return r.resolve(ctx, alias, depth+1)
			}
		}
	}
	return r.resolveBySystem(ctx, name)
}

func (r *Resolver) resolveBySystem(ctx context.Context, name string) ([]netip.Addr, error) {
	items, err := r.system.LookupNetIP(ctx, "ip", name+".")
	if notFound(err) || (err == nil && len(items) == 0) {
		return nil, ErrNoRecord
	}
	return unique(items), err
}

// askServer returns the addresses, or the alias that has to be followed.
func (r *Resolver) askServer(ctx context.Context, server netip.Addr, name string) ([]netip.Addr, string, error) {
	var mu sync.Mutex
	var items []netip.Addr
	alias := ""
	group, groupCtx := errgroup.WithContext(ctx)
	for _, kind := range []uint16{dns.TypeA, dns.TypeAAAA} {
		group.Go(func() error {
			answer, err := r.query(groupCtx, server, name, kind)
			if err != nil {
				return err
			}
			if !answer.Authoritative || (answer.Rcode != dns.RcodeSuccess && answer.Rcode != dns.RcodeNameError) {
				return errors.New("the name server does not know the domain")
			}
			mu.Lock()
			defer mu.Unlock()
			for _, record := range answer.Answer {
				switch record := record.(type) {
				case *dns.A:
					if address, ok := netip.AddrFromSlice(record.A); ok {
						items = append(items, address.Unmap())
					}
				case *dns.AAAA:
					if address, ok := netip.AddrFromSlice(record.AAAA); ok {
						items = append(items, address)
					}
				case *dns.CNAME:
					alias = clean(record.Target)
				}
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, "", err
	}
	if len(items) == 0 && alias == "" {
		return nil, "", ErrNoRecord
	}
	return unique(items), alias, nil
}

// Zone returns the domain that a name is managed in and its name servers.
func (r *Resolver) Zone(ctx context.Context, name string) (string, []string, error) {
	name = clean(name)
	r.mu.Lock()
	known, ok := r.zones[name]
	r.mu.Unlock()
	if ok && r.now().Before(known.until) {
		return known.name, known.servers, nil
	}
	zone, err := r.apex(ctx, name)
	if err != nil {
		return "", nil, err
	}
	records, err := r.system.LookupNS(ctx, dns.Fqdn(zone))
	if err != nil {
		return "", nil, err
	}
	found := cachedZone{name: clean(zone), until: r.now().Add(zoneMaxAge)}
	for _, record := range records {
		found.servers = append(found.servers, clean(record.Host))
	}
	slices.Sort(found.servers)
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.zones) >= maxCached {
		clear(r.zones)
	}
	r.zones[name] = found
	return found.name, found.servers, nil
}

// NameServers returns the addresses of name servers that answer for the domain of
// a name right now, or nothing when they cannot be reached from here.
func (r *Resolver) NameServers(ctx context.Context, name string) []string {
	zone, servers, err := r.Zone(ctx, name)
	if err != nil {
		return nil
	}
	var out []string
	for _, server := range r.serverAddresses(ctx, servers) {
		if answer, err := r.query(ctx, server, zone, dns.TypeSOA); err == nil && answer.Authoritative {
			out = append(out, net.JoinHostPort(server.String(), "53"))
		}
	}
	return out
}

func (r *Resolver) serverAddresses(ctx context.Context, servers []string) []netip.Addr {
	var items []netip.Addr
	for _, server := range servers[:min(len(servers), 3)] {
		found, err := r.system.LookupNetIP(ctx, "ip4", server+".")
		if err != nil || len(found) == 0 {
			continue
		}
		items = append(items, found[0].Unmap())
	}
	return items
}

func notFound(err error) bool {
	var known *net.DNSError
	return errors.As(err, &known) && known.IsNotFound
}

func unique(items []netip.Addr) []netip.Addr {
	out := make([]netip.Addr, 0, len(items))
	for _, item := range items {
		out = append(out, item.Unmap())
	}
	slices.SortFunc(out, netip.Addr.Compare)
	return slices.Compact(out)
}

func clean(name string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
}
