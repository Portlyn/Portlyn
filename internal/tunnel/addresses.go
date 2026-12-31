package tunnel

import (
	"context"
	"errors"
	"fmt"

	"portlyn/internal/domain"
)

type addresses struct {
	nodes   map[uint]string
	clients map[uint]string
}

type addressPlan struct {
	before addresses
	after  addresses
}

// planAddresses finds a place for every node and device that the network of
// the tunnel no longer covers. Nodes learn their new address themselves,
// devices need a new config.
func (m *Manager) planAddresses(ctx context.Context, settings *domain.AppSettings) (addressPlan, error) {
	plan := addressPlan{
		before: addresses{map[uint]string{}, map[uint]string{}},
		after:  addresses{map[uint]string{}, map[uint]string{}},
	}
	pool, err := m.loadPool(ctx, settings)
	if err != nil {
		return plan, err
	}
	move := func(id uint, current string, before, after map[uint]string) error {
		if current == "" || pool.Fits(current) {
			return nil
		}
		address, err := pool.Allocate()
		if errors.Is(err, ErrPoolExhausted) {
			return &SettingError{"tunnel_network_small", fmt.Sprintf("%s has too few addresses for the nodes and devices", pool.Prefix())}
		}
		before[id], after[id] = current, address.String()
		return err
	}
	nodes, err := m.nodes.List(ctx)
	if err != nil {
		return plan, err
	}
	for _, node := range nodes {
		if err := move(node.ID, node.WGTunnelIP, plan.before.nodes, plan.after.nodes); err != nil {
			return plan, err
		}
	}
	if m.clients == nil {
		return plan, nil
	}
	clients, err := m.clients.List(ctx)
	if err != nil {
		return plan, err
	}
	for _, client := range clients {
		if err := move(client.ID, client.WGTunnelIP, plan.before.clients, plan.after.clients); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

func (m *Manager) assignAddresses(ctx context.Context, wanted addresses) error {
	for id, address := range wanted.nodes {
		node, err := m.nodes.GetByID(ctx, id)
		if err != nil {
			return err
		}
		node.WGTunnelIP, node.WGAllowedIPs = address, address+"/32"
		if err := m.nodes.Update(ctx, node); err != nil {
			return err
		}
	}
	for id, address := range wanted.clients {
		client, err := m.clients.GetByID(ctx, id)
		if err != nil {
			return err
		}
		client.WGTunnelIP = address
		if err := m.clients.Update(ctx, client); err != nil {
			return err
		}
	}
	return nil
}
