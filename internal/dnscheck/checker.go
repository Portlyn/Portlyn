package dnscheck

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

type State string

const (
	StateHere       State = "here"
	StateMissing    State = "missing"
	StateElsewhere  State = "elsewhere"
	StateCloudflare State = "cloudflare"
	StatePrivate    State = "private"
	// StateUnknown means that nobody could be asked.
	StateUnknown State = "unknown"
)

// Status is where a name leads.
type Status struct {
	Name      string       `json:"name"`
	State     State        `json:"state"`
	Addresses []netip.Addr `json:"addresses"`
	// Reached is true when a request to the name came back to this hub.
	Reached bool `json:"reached"`
}

const (
	reachMaxAge   = time.Minute
	learnedMaxAge = time.Hour
	parallel      = 8
)

type Checker struct {
	*Resolver
	hints func(ctx context.Context) Hints
	own   func() []netip.Addr
	reach func(ctx context.Context, name string, address netip.Addr) bool

	reachMu sync.Mutex
	reached map[string]reachResult
	learned map[netip.Addr]time.Time
}

type reachResult struct {
	ok    bool
	until time.Time
}

// NewChecker needs the secret that proves that an answer comes from this hub.
func NewChecker(secret string, hints func(ctx context.Context) Hints) *Checker {
	return &Checker{
		Resolver: NewResolver(),
		hints:    hints,
		own:      OwnAddresses,
		reach:    NewReach(secret).Try,
		reached:  map[string]reachResult{},
		learned:  map[netip.Addr]time.Time{},
	}
}

// Public returns the addresses of the hub and whether an admin entered them.
func (c *Checker) Public(ctx context.Context) ([]netip.Addr, bool) {
	hints := c.hints(ctx)
	found := c.PublicAddresses(ctx, hints, c.own())
	if len(hints.Fixed) > 0 && len(found) > 0 {
		return found, true
	}
	c.reachMu.Lock()
	defer c.reachMu.Unlock()
	for address, until := range c.learned {
		if c.now().Before(until) && !slices.Contains(found, address) {
			found = append(found, address)
		}
	}
	return found, false
}

// Check tells where a name leads. An unknown address that brings a request back
// to the hub belongs to it.
func (c *Checker) Check(ctx context.Context, name string) Status {
	public, _ := c.Public(ctx)
	return c.check(ctx, name, public)
}

func (c *Checker) CheckAll(ctx context.Context, names []string) []Status {
	public, _ := c.Public(ctx)
	out := make([]Status, len(names))
	var group errgroup.Group
	group.SetLimit(parallel)
	for i, name := range names {
		group.Go(func() error {
			out[i] = c.check(ctx, name, public)
			return nil
		})
	}
	_ = group.Wait()
	return out
}

func (c *Checker) check(ctx context.Context, name string, public []netip.Addr) Status {
	status := Status{Name: clean(name), State: StateUnknown, Addresses: []netip.Addr{}}
	items, err := c.Addresses(ctx, name)
	if errors.Is(err, ErrNoRecord) {
		status.State = StateMissing
		return status
	}
	if err != nil {
		return status
	}
	status.Addresses = items
	status.State = judge(items, public)
	if status.State == StateElsewhere || status.State == StateCloudflare {
		for _, address := range items {
			if Public(address) && c.tryReach(ctx, status.Name, address) {
				status.Reached = true
				if status.State == StateElsewhere {
					status.State = StateHere
					c.learn(address)
				}
				break
			}
		}
	}
	return status
}

// Reach asks the name over the internet and waits for the own answer.
func (c *Checker) Reach(ctx context.Context, status Status) bool {
	if status.Reached {
		return true
	}
	for _, address := range status.Addresses {
		if Public(address) && c.tryReach(ctx, status.Name, address) {
			return true
		}
	}
	return false
}

func (c *Checker) tryReach(ctx context.Context, name string, address netip.Addr) bool {
	key := name + " " + address.String()
	c.reachMu.Lock()
	known, ok := c.reached[key]
	c.reachMu.Unlock()
	if ok && c.now().Before(known.until) {
		return known.ok
	}
	result := reachResult{ok: c.reach(ctx, name, address)}
	if ctx.Err() != nil {
		return result.ok
	}
	c.reachMu.Lock()
	defer c.reachMu.Unlock()
	if len(c.reached) >= maxCached {
		clear(c.reached)
	}
	result.until = c.now().Add(reachMaxAge)
	c.reached[key] = result
	return result.ok
}

func (c *Checker) learn(address netip.Addr) {
	c.reachMu.Lock()
	defer c.reachMu.Unlock()
	c.learned[address] = c.now().Add(learnedMaxAge)
}

// Forget drops everything remembered about the names.
func (c *Checker) Forget(names ...string) {
	c.Resolver.Forget(names...)
	c.reachMu.Lock()
	defer c.reachMu.Unlock()
	clear(c.reached)
}

func judge(items, public []netip.Addr) State {
	private := true
	for _, item := range items {
		if slices.Contains(public, item) {
			return StateHere
		}
		if BehindCloudflare(item) {
			return StateCloudflare
		}
		private = private && !Public(item)
	}
	if private {
		return StatePrivate
	}
	return StateElsewhere
}
