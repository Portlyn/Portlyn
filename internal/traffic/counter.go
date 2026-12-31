// Package traffic counts requests, connections and bytes per hour, and
// estimates how many visitors there were without storing who they are.
package traffic

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
	"portlyn/internal/portforward"
)

const (
	saveEvery = 15 * time.Second
	dropEvery = 24 * time.Hour
	// Keep covers this month and the one before.
	Keep = 62 * 24 * time.Hour
)

type Store interface {
	Add(ctx context.Context, hours []domain.TrafficHour, visitors []domain.TrafficVisitors) error
	DropBefore(ctx context.Context, before time.Time) error
}

type Options struct {
	Store Store
	// Key makes the hash of an address useless to others. All hubs need the same.
	Key    []byte
	Logger *slog.Logger
	Now    func() time.Time
}

type hourKey struct {
	hour         int64
	kind, target string
}

type visitorKey struct {
	day    int64
	target string
}

type Counter struct {
	opts Options
	hub  string

	saving sync.Mutex
	totals func() map[uint]portforward.Totals
	ports  map[uint]portforward.Totals

	mu       sync.Mutex
	hours    map[hourKey]*domain.TrafficHour
	visitors map[visitorKey]*Sketch
	changed  map[visitorKey]bool
	day      int64
	salt     []byte
}

func NewCounter(opts Options) *Counter {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	return &Counter{
		opts: opts, hub: hex.EncodeToString(id), ports: map[uint]portforward.Totals{},
		hours: map[hourKey]*domain.TrafficHour{}, visitors: map[visitorKey]*Sketch{}, changed: map[visitorKey]bool{},
	}
}

// Request counts one finished request. It only touches memory.
func (c *Counter) Request(entry accesslog.Entry) {
	now := c.opts.Now()
	service := strconv.FormatUint(uint64(entry.ServiceID), 10)
	sum := domain.TrafficHour{Requests: 1, BytesIn: entry.BytesIn, BytesOut: int64(entry.Bytes)}
	switch {
	case entry.Result() == accesslog.ResultRefused:
		sum.Refused = 1
	case entry.Status >= 500:
		sum.Errors = 1
	}
	visitor, known := visitorOf(entry)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.add(now, domain.TrafficService, service, sum)
	if entry.Country != "" {
		c.add(now, domain.TrafficCountry, entry.Country, sum)
	}
	if known {
		hash := c.hash(now, visitor)
		c.see(now, service, hash)
		c.see(now, domain.TrafficAll, hash)
	}
}

// visitorOf returns whom a request counts for. Devices change the second half
// of an IPv6 address all the time. Whoever was turned away is no visitor.
func visitorOf(entry accesslog.Entry) (netip.Addr, bool) {
	if entry.ServiceID == 0 || entry.Outcome != accesslog.OutcomeProxied {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(entry.RemoteAddr)
	if err != nil {
		return netip.Addr{}, false
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is6() {
		network, _ := addr.Prefix(64)
		addr = network.Addr()
	}
	return addr, true
}

func (c *Counter) add(now time.Time, kind, target string, sum domain.TrafficHour) {
	key := hourKey{now.Unix() / 3600, kind, target}
	item := c.hours[key]
	if item == nil {
		item = &domain.TrafficHour{Hour: key.hour, Kind: kind, Target: target}
		c.hours[key] = item
	}
	plus(item, sum)
}

func plus(item *domain.TrafficHour, sum domain.TrafficHour) {
	item.Requests += sum.Requests
	item.Errors += sum.Errors
	item.Refused += sum.Refused
	item.BytesIn += sum.BytesIn
	item.BytesOut += sum.BytesOut
}

// hash changes with every day, so nobody can be followed from one to the next.
func (c *Counter) hash(now time.Time, addr netip.Addr) uint64 {
	if day := now.Unix() / 86400; c.salt == nil || day != c.day {
		mac := hmac.New(sha256.New, c.opts.Key)
		mac.Write([]byte("visitors " + strconv.FormatInt(day, 10)))
		c.day, c.salt = day, mac.Sum(nil)
	}
	sum := sha256.Sum256(append(c.salt[:len(c.salt):len(c.salt)], addr.AsSlice()...))
	return binary.BigEndian.Uint64(sum[:])
}

func (c *Counter) see(now time.Time, target string, hash uint64) {
	key := visitorKey{now.Unix() / 86400, target}
	sketch := c.visitors[key]
	if sketch == nil {
		sketch = &Sketch{}
		c.visitors[key] = sketch
	}
	if sketch.Add(hash) {
		c.changed[key] = true
	}
}

// Save writes what was counted since the last time. After an error everything
// stays for the next attempt.
func (c *Counter) Save(ctx context.Context) error {
	c.saving.Lock()
	defer c.saving.Unlock()
	now := c.opts.Now()
	c.countPorts(now)

	c.mu.Lock()
	taken := c.hours
	c.hours = map[hourKey]*domain.TrafficHour{}
	hours := make([]domain.TrafficHour, 0, len(taken))
	for _, item := range taken {
		hours = append(hours, *item)
	}
	seen := c.changed
	c.changed = map[visitorKey]bool{}
	visitors := make([]domain.TrafficVisitors, 0, len(seen))
	for key := range seen {
		visitors = append(visitors, domain.TrafficVisitors{Day: key.day, Target: key.target, Hub: c.hub, Sketch: c.visitors[key].Bytes()})
	}
	c.mu.Unlock()
	if len(hours) == 0 && len(visitors) == 0 {
		return nil
	}

	// Two hubs that write the same records in another order could block each other.
	slices.SortFunc(hours, func(a, b domain.TrafficHour) int {
		return cmp.Or(cmp.Compare(a.Hour, b.Hour), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Target, b.Target))
	})
	err := c.opts.Store.Add(ctx, hours, visitors)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		for _, item := range hours {
			key := hourKey{item.Hour, item.Kind, item.Target}
			if newer := c.hours[key]; newer != nil {
				plus(&item, *newer)
			}
			c.hours[key] = &item
		}
		for key := range seen {
			c.changed[key] = true
		}
		return err
	}
	for key := range c.visitors {
		if key.day < now.Unix()/86400 && !c.changed[key] {
			delete(c.visitors, key)
		}
	}
	return nil
}

func (c *Counter) countPorts(now time.Time) {
	if c.totals == nil {
		return
	}
	current := c.totals()
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, total := range current {
		last := c.ports[id]
		if total == last {
			continue
		}
		c.add(now, domain.TrafficPort, strconv.FormatUint(uint64(id), 10), domain.TrafficHour{
			Requests: total.Connections - last.Connections + total.Refused - last.Refused, Refused: total.Refused - last.Refused,
			BytesIn: total.BytesIn - last.BytesIn, BytesOut: total.BytesOut - last.BytesOut,
		})
	}
	c.ports = current
}

// Start saves regularly. The totals of the ports only ever grow, what they gained
// since the last time belongs to the current hour.
func (c *Counter) Start(ctx context.Context, totals func() map[uint]portforward.Totals) {
	c.totals = totals
	go func() {
		ticker := time.NewTicker(saveEvery)
		defer ticker.Stop()
		var dropped time.Time
		for {
			if now := c.opts.Now(); now.Sub(dropped) > dropEvery {
				if err := c.opts.Store.DropBefore(ctx, now.Add(-Keep)); err == nil {
					dropped = now
				} else if ctx.Err() == nil {
					c.opts.Logger.Warn("traffic: removing old numbers failed", "error", err)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			if err := c.Save(ctx); err != nil && ctx.Err() == nil {
				c.opts.Logger.Warn("traffic: saving failed", "error", err)
			}
		}
	}()
}
