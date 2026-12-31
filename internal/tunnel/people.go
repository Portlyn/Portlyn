package tunnel

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"portlyn/internal/domain"
)

var (
	ErrTooManyDevices = errors.New("this person has as many devices as allowed")
	ErrNotOwnDevice   = errors.New("this device belongs to somebody else")
)

type PeopleRepo interface {
	List(ctx context.Context) ([]domain.User, error)
}

// SetPeople tells the manager who may still use their devices. Without it, the
// devices of people stay locked out.
func (m *Manager) SetPeople(people PeopleRepo) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.people = people
}

// usableClients leaves out devices that are turned off, have no key or belong
// to a person who is deactivated or gone.
func (m *Manager) usableClients(ctx context.Context) ([]domain.Client, error) {
	if m.clients == nil {
		return nil, nil
	}
	clients, err := m.clients.List(ctx)
	if err != nil {
		return nil, err
	}
	active := map[uint]bool{}
	if m.people != nil && slices.ContainsFunc(clients, func(client domain.Client) bool { return client.UserID != nil }) {
		people, err := m.people.List(ctx)
		if err != nil {
			return nil, err
		}
		for _, person := range people {
			active[person.ID] = person.Active
		}
	}
	return slices.DeleteFunc(slices.Clone(clients), func(client domain.Client) bool {
		return !client.Enabled || strings.TrimSpace(client.WGPublicKey) == "" || strings.TrimSpace(client.WGTunnelIP) == "" ||
			client.UserID != nil && !active[*client.UserID]
	}), nil
}

// AddOwnDevice adds a device that a person set up without an admin. It reaches
// the services of the hub and no network.
func (m *Manager) AddOwnDevice(ctx context.Context, userID uint, name string) (*ClientBundle, *domain.Client, error) {
	return m.provision(ctx, NewDevice{Name: name, UserID: &userID}, true)
}

func (m *Manager) checkDeviceLimit(ctx context.Context, settings *domain.AppSettings, userID uint) error {
	clients, err := m.clients.List(ctx)
	if err != nil {
		return err
	}
	own := 0
	for _, client := range clients {
		if client.UserID != nil && *client.UserID == userID {
			own++
		}
	}
	if own >= settings.DevicesPerPerson {
		return ErrTooManyDevices
	}
	return nil
}

// DeviceAt returns the device behind an address inside the tunnel. The key of
// the peer has to match, because the address may have moved to another device
// that this hub has not heard of yet.
func (m *Manager) DeviceAt(ctx context.Context, addr netip.Addr) (*domain.Client, bool) {
	server := m.Server()
	if server == nil || m.clients == nil {
		return nil, false
	}
	key, ok := server.PeerAt(addr)
	if !ok {
		return nil, false
	}
	client, err := m.clients.GetByTunnelIP(ctx, addr.Unmap().String())
	if err != nil || !client.Enabled || strings.TrimSpace(client.WGPublicKey) != strings.TrimSpace(key) {
		return nil, false
	}
	return client, true
}
