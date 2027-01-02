package networks

import (
	"context"
	"log/slog"
	"net/netip"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
)

const watchInterval = 10 * time.Second

type Recorder interface {
	SaveNodeAddress(ctx context.Context, item domain.NodeAddress) error
}

// Record keeps the address a node was seen with. Local ones say nothing about
// where it is on the internet and are left out.
func Record(ctx context.Context, recorder Recorder, nodeID uint, source string, addr netip.Addr, shared bool) error {
	addr = addr.Unmap().WithZone("")
	if !addr.IsGlobalUnicast() || geoip.IsLocal(addr) {
		return nil
	}
	family := 6
	if addr.Is4() {
		family = 4
	}
	return recorder.SaveNodeAddress(ctx, domain.NodeAddress{
		NodeID: nodeID, Source: source, Family: family, Address: addr.String(), Shared: shared && family == 4, SeenAt: time.Now().UTC(),
	})
}

type Tunnel interface {
	// PeerEndpoints maps the public key of every connected peer to its address.
	PeerEndpoints() map[string]netip.Addr
}

type Nodes interface {
	List(ctx context.Context) ([]domain.Node, error)
}

// Watch takes the addresses of nodes from the tunnel. They arrive here directly,
// even when a proxy stands in front of the dashboard.
func Watch(ctx context.Context, tunnel Tunnel, nodes Nodes, recorder Recorder, logger *slog.Logger) {
	go func() {
		ticker := time.NewTicker(watchInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := recordPeers(ctx, tunnel, nodes, recorder); err != nil && ctx.Err() == nil {
					logger.Warn("named networks: saving node addresses failed", "error", err)
				}
			}
		}
	}()
}

func recordPeers(ctx context.Context, tunnel Tunnel, nodes Nodes, recorder Recorder) error {
	endpoints := tunnel.PeerEndpoints()
	if len(endpoints) == 0 {
		return nil
	}
	items, err := nodes.List(ctx)
	if err != nil {
		return err
	}
	for _, node := range items {
		if addr, ok := endpoints[node.WGPublicKey]; ok {
			if err := Record(ctx, recorder, node.ID, domain.NodeAddressTunnel, addr, false); err != nil {
				return err
			}
		}
	}
	return nil
}
