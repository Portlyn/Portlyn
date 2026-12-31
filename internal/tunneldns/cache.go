package tunneldns

import (
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const (
	cacheSize   = 4096
	maxTTL      = time.Hour
	negativeTTL = 30 * time.Second
)

type cacheKey struct {
	name         string
	qtype        uint16
	dnssec, noCD bool
}

type cached struct {
	msg    *dns.Msg
	stored time.Time
	until  time.Time
}

type cache struct {
	mu    sync.Mutex
	items map[cacheKey]cached
	now   func() time.Time
}

func keyOf(req *dns.Msg) cacheKey {
	key := cacheKey{name: strings.ToLower(req.Question[0].Name), qtype: req.Question[0].Qtype, noCD: !req.CheckingDisabled}
	if opt := req.IsEdns0(); opt != nil {
		key.dnssec = opt.Do()
	}
	return key
}

func (c *cache) get(key cacheKey) *dns.Msg {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.items[key]
	now := c.now()
	if !ok || !now.Before(item.until) {
		delete(c.items, key)
		return nil
	}
	msg := item.msg.Copy()
	age := uint32(now.Sub(item.stored) / time.Second)
	eachRecord(msg, func(header *dns.RR_Header) {
		header.Ttl -= min(header.Ttl, age)
	})
	return msg
}

func (c *cache) put(key cacheKey, msg *dns.Msg) {
	if msg.Truncated || (msg.Rcode != dns.RcodeSuccess && msg.Rcode != dns.RcodeNameError) {
		return
	}
	ttl := maxTTL
	if len(msg.Answer) == 0 {
		ttl = negativeTTL
	}
	eachRecord(msg, func(header *dns.RR_Header) {
		ttl = min(ttl, time.Duration(header.Ttl)*time.Second)
	})
	if ttl <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.items) >= cacheSize {
		for old, item := range c.items {
			if !now.Before(item.until) {
				delete(c.items, old)
			}
		}
	}
	for old := range c.items {
		if len(c.items) < cacheSize {
			break
		}
		delete(c.items, old)
	}
	c.items[key] = cached{msg: msg.Copy(), stored: now, until: now.Add(ttl)}
}

func eachRecord(msg *dns.Msg, visit func(*dns.RR_Header)) {
	for _, section := range [][]dns.RR{msg.Answer, msg.Ns, msg.Extra} {
		for _, record := range section {
			if record.Header().Rrtype != dns.TypeOPT {
				visit(record.Header())
			}
		}
	}
}
