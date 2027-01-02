package tunnel

import (
	"context"

	"portlyn/internal/domain"
)

type serverState struct{ attached, running bool }

func (m *Manager) stateLocked() serverState {
	if m.rehearsal != nil {
		return *m.rehearsal
	}
	return serverState{attached: m.server != nil, running: m.server != nil && m.server.Started()}
}

// Rehearsal makes managers for a transaction. They check settings like this
// manager does, but leave the server, the nodes and the disk alone. It has to
// be called before the transaction, others may wait for the database while they
// use this manager.
func (m *Manager) Rehearsal() func(NodeRepo, ClientRepo, SettingsRepo) *Manager {
	state := serverState{}
	if m != nil {
		m.mu.Lock()
		state = m.stateLocked()
		m.mu.Unlock()
	}
	return func(nodes NodeRepo, clients ClientRepo, settings SettingsRepo) *Manager {
		return &Manager{nodes: nodes, clients: clients, settings: settings, rehearsal: &state}
	}
}

// Switch puts settings into effect that a rehearsal has stored. The nodes are
// those from before, they can only be told at their old addresses.
func (m *Manager) Switch(ctx context.Context, before *domain.AppSettings, nodes []domain.Node) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	settings, err := m.settings.Get(ctx)
	if err != nil {
		return err
	}
	m.tellMovedLocked(ctx, before, settings, nodes)
	if err := m.applyLocked(ctx, settings); err != nil {
		return err
	}
	return m.writeServerConfigLocked(ctx, settings)
}

// tellMovedLocked lets connected nodes know that the server moves.
func (m *Manager) tellMovedLocked(ctx context.Context, before, after *domain.AppSettings, nodes []domain.Node) {
	if !after.TunnelEnabled || !networkMoved(before, after) && domain.TunnelEndpoint(before) == domain.TunnelEndpoint(after) {
		return
	}
	connected := make([]string, 0, len(nodes))
	for _, node := range nodes {
		connected = append(connected, node.WGTunnelIP)
	}
	m.tellLocked(ctx, CommandRefresh, connected...)
}

func networkMoved(before, after *domain.AppSettings) bool {
	return before.TunnelCIDR != after.TunnelCIDR || before.TunnelServerTunnelIP != after.TunnelServerTunnelIP
}
