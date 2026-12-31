package http

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	stdhttp "net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"portlyn/internal/tunnel"
)

const (
	nodeSyncInterval = 15 * time.Second
	nodeSyncDelay    = 50 * time.Millisecond
)

// nodeChanges remembers the last configuration each node got or was told
// about, so that nodes hear about changes and only about changes.
type nodeChanges struct {
	mu      sync.Mutex
	known   map[uint][sha256.Size]byte
	trigger chan struct{}
}

func (c *nodeChanges) sent(id uint, answer tunnelTargetsResponse) (changed bool) {
	raw, err := json.Marshal(answer)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(raw)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.known == nil {
		c.known = make(map[uint][sha256.Size]byte)
	}
	changed = c.known[id] != sum
	c.known[id] = sum
	return changed
}

func (c *nodeChanges) request() {
	select {
	case c.trigger <- struct{}{}:
	default:
	}
}

// nodeChangeMiddleware lets the nodes know after every change an admin made.
func (s *Server) nodeChangeMiddleware(next stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		if r.Method == stdhttp.MethodGet || r.Method == stdhttp.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		wrapped := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(wrapped, r)
		if wrapped.Status() < stdhttp.StatusBadRequest {
			s.nodeChanges.request()
		}
	})
}

// RunNodeSync keeps the tunnel and the nodes up to date until ctx ends. The
// interval covers changes made on other hubs.
func (s *Server) RunNodeSync(ctx context.Context) {
	ticker := time.NewTicker(nodeSyncInterval)
	defer ticker.Stop()
	problem := ""
	for {
		current := ""
		if err := s.SyncNodes(ctx); err != nil && ctx.Err() == nil {
			current = err.Error()
			if current != problem {
				s.logger.Warn("tunnel: sync failed", "error", err)
			}
		}
		problem = current
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.nodeChanges.trigger:
			time.Sleep(nodeSyncDelay)
		}
	}
}

func (s *Server) SyncNodes(ctx context.Context) error {
	if s.tunnel == nil {
		return nil
	}
	if err := s.tunnel.Sync(ctx); err != nil {
		return err
	}
	nodes, err := s.nodes.List(ctx)
	if err != nil {
		return err
	}
	handshakes := s.tunnel.PeerHandshakes()
	for i := range nodes {
		node := &nodes[i]
		if at, ok := handshakes[node.WGPublicKey]; !ok || time.Since(at) > tunnelAliveFor {
			continue
		}
		answer, err := s.tunnelTargets(ctx, node)
		if err != nil {
			return err
		}
		if s.nodeChanges.sent(node.ID, answer) {
			go func() { _ = s.tunnel.Tell(ctx, node.WGTunnelIP, tunnel.CommandRefresh) }()
		}
	}
	return nil
}
