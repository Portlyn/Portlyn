package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"portlyn/internal/domain"
)

const (
	// quickDialTimeout applies where another target can take over.
	quickDialTimeout = 3 * time.Second
	targetCookie     = "portlyn_target_"
)

// RouteTarget is one place of a service that has several, or one that may sleep.
type RouteTarget struct {
	domain.ServiceTarget
	url     string
	handler http.Handler
}

// attempt is one try at one target. The handler of the target leaves its error
// here instead of answering the visitor.
type attempt struct {
	err      error
	state    atomic.Int32
	answered func(*http.Response)
}

const (
	attemptAnswered = 1
	attemptLost     = 2
)

var errTargetLost = errors.New("the target stopped answering")

func (a *attempt) lost() bool {
	return a.state.Load() == attemptLost
}

func (a *attempt) respond(resp *http.Response) error {
	if !a.state.CompareAndSwap(0, attemptAnswered) {
		return errTargetLost
	}
	a.answered(resp)
	return nil
}

type attemptKey struct{}

func attemptOf(ctx context.Context) *attempt {
	try, _ := ctx.Value(attemptKey{}).(*attempt)
	return try
}

type dialFunc = func(ctx context.Context, network, address string) (net.Conn, error)

// quickWhenSeveral gives up on a silent machine sooner if the request may go
// elsewhere. The transport hands the values of the request on to the dial.
func quickWhenSeveral(dial dialFunc) dialFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if attemptOf(ctx) == nil {
			return dial(ctx, network, address)
		}
		ctx, cancel := context.WithTimeout(ctx, quickDialTimeout)
		defer cancel()
		conn, err := dial(ctx, network, address)
		if err != nil {
			return nil, &net.OpError{Op: "dial", Net: network, Err: err}
		}
		return conn, nil
	}
}

func notConnected(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

func (m *Manager) routeWithTargets(config RouteConfig) (Route, error) {
	service := config.Service
	service.TargetURL = config.TargetURL
	var route Route
	for _, target := range service.AllTargets() {
		single := config
		single.TargetURL, single.Service = target.URL, service.At(target)
		if target.NodeID != nil {
			// Without its node the address would mean something in the network of the hub.
			if _, ok := domain.ResolveNodeTarget(single.Service, target.URL); !ok {
				continue
			}
		}
		built, err := m.routeFromConfig(single)
		if err != nil {
			return Route{}, err
		}
		targets := append(route.Targets, RouteTarget{ServiceTarget: target, url: built.TargetURL, handler: built.ReverseProxyHandler})
		if len(targets) == 1 {
			route = built
		}
		route.Targets = targets
	}
	if len(route.Targets) == 0 {
		return Route{}, fmt.Errorf("no node of service %d has a tunnel", config.ServiceID)
	}
	route.Service, route.ReverseProxyHandler = config.Service, nil
	return route, nil
}

// serveTargets passes the request to the first target that answers.
func (m *Manager) serveTargets(w http.ResponseWriter, r *http.Request, route *Route, sticky uint, mayWake bool) (outcome, reason string) {
	order := m.orderTargets(*route, sticky)
	safe := isIdempotentMethod(r.Method) && r.ContentLength == 0
	if r.Body != nil && r.Body != http.NoBody {
		r.Body = io.NopCloser(r.Body)
	}
	unreachable, sent := false, false
	for _, target := range order {
		known := m.targets.rank(target.ID, route.Service.LastDeployedAt, time.Now()) > 0
		route.TargetURL = target.url
		try, stop := m.tryTarget(w, r, *route, target, sticky)
		stop()
		if try.err == nil {
			return "proxied", "upstream"
		}
		if r.Context().Err() != nil {
			refuse(w, r, http.StatusBadGateway, "upstream_unavailable", "upstream target request failed", notAnswering(*route))
			return "proxied", "upstream"
		}
		dialFailed := notConnected(try.err)
		// A node takes the connection first and hangs up when the target refuses.
		gone := dialFailed || try.lost() || (target.NodeID != nil && hungUp(try.err))
		if gone {
			unreachable = true
			m.targets.failed(target.ID, time.Now())
		}
		var timeout net.Error
		waited := errors.As(try.err, &timeout) && timeout.Timeout()
		if waited && !dialFailed && !try.lost() {
			break
		}
		if !dialFailed && !safe {
			sent = !known || !gone
			break
		}
	}
	if unreachable && mayWake && m.waitForWake(w, r, *route, sent) {
		return "waking", "target_asleep"
	}
	refuse(w, r, http.StatusBadGateway, "upstream_unavailable", "upstream target request failed", notAnswering(*route))
	return "proxied", "upstream"
}

func (m *Manager) tryTarget(w http.ResponseWriter, r *http.Request, route Route, target RouteTarget, sticky uint) (*attempt, func()) {
	ctx, cancel := context.WithCancel(r.Context())
	try := &attempt{}
	stop := func() bool { return true }
	if len(route.Targets) > 1 {
		// A machine that lost its power leaves open connections behind, on which a
		// request would wait for minutes.
		stop = time.AfterFunc(quickDialTimeout, func() {
			if !m.accepts(ctx, target) && ctx.Err() == nil && try.state.CompareAndSwap(0, attemptLost) {
				cancel()
			}
		}).Stop
	}
	try.answered = func(resp *http.Response) {
		stop()
		m.targets.answered(target.ID)
		if route.Service.SpreadTargets && target.ID != sticky {
			m.stickToTarget(resp, r, route, target.ID)
		}
	}
	target.handler.ServeHTTP(w, r.WithContext(context.WithValue(ctx, attemptKey{}, try)))
	return try, func() {
		stop()
		cancel()
	}
}

func (m *Manager) accepts(ctx context.Context, target RouteTarget) bool {
	address, ok := dialAddress(target.url)
	if !ok {
		return true
	}
	dial := m.transport.DialContext
	if target.NodeID != nil && m.tunnelTransport != nil {
		dial = m.tunnelTransport.DialContext
	}
	conn, err := dial(context.WithValue(ctx, attemptKey{}, &attempt{}), "tcp", address)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func hungUp(err error) bool {
	var op *net.OpError
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || (errors.As(err, &op) && op.Op == "read" && !op.Timeout())
}

// orderTargets puts what answers first. The rest follows, because what is known
// about it may be out of date.
func (m *Manager) orderTargets(route Route, sticky uint) []RouteTarget {
	now := time.Now()
	rank := func(target RouteTarget) int {
		return m.targets.rank(target.ID, route.Service.LastDeployedAt, now)
	}
	order := slices.Clone(route.Targets)
	slices.SortStableFunc(order, func(a, b RouteTarget) int { return rank(a) - rank(b) })
	if !route.Service.SpreadTargets {
		return order
	}
	healthy := 0
	for healthy < len(order) && rank(order[healthy]) == 0 {
		healthy++
	}
	if healthy < 2 {
		return order
	}
	chosen := slices.IndexFunc(order[:healthy], func(target RouteTarget) bool { return target.ID == sticky })
	if chosen < 0 {
		chosen = int(m.targets.turn.Add(1) % uint64(healthy))
	}
	picked := order[chosen]
	return slices.Insert(slices.Delete(order, chosen, chosen+1), 0, picked)
}

func targetCookieName(route Route) string {
	return targetCookie + strconv.FormatUint(uint64(route.ServiceID), 10)
}

// stickyTarget has to be asked before the cookies of Portlyn are removed.
func stickyTarget(r *http.Request, route Route) uint {
	if !route.Service.SpreadTargets {
		return 0
	}
	cookie, err := r.Cookie(targetCookieName(route))
	if err != nil {
		return 0
	}
	id, _ := strconv.ParseUint(cookie.Value, 10, strconv.IntSize)
	return uint(id)
}

// stickToTarget keeps a visitor on one target, where the app has the session.
func (m *Manager) stickToTarget(resp *http.Response, r *http.Request, route Route, targetID uint) {
	resp.Header.Add("Set-Cookie", (&http.Cookie{
		Name:     targetCookieName(route),
		Value:    strconv.FormatUint(uint64(targetID), 10),
		Path:     route.Path,
		HttpOnly: true,
		Secure:   m.forwardedProto(r) == "https",
		SameSite: http.SameSiteLaxMode,
	}).String())
}
