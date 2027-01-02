package store

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"

	"gorm.io/gorm"

	"portlyn/internal/domain"
	"portlyn/internal/games"
)

const (
	tunnelPortFirst = 60000
	tunnelPortLast  = 65535
)

var ErrTunnelPortsExhausted = errors.New("no free tunnel ports left")

type PortConflictError struct {
	Name string
	// ByHostname is true when both could share the port with a host name each.
	ByHostname bool
}

func (e *PortConflictError) Error() string {
	if e.ByHostname {
		return fmt.Sprintf("port is already used by %q, both need a host name of their own to share it", e.Name)
	}
	return fmt.Sprintf("port is already used by %q", e.Name)
}

type PortForwardStore struct {
	db *gorm.DB
}

func NewPortForwardStore(db *gorm.DB) *PortForwardStore {
	return &PortForwardStore{db: db}
}

func (s *PortForwardStore) List(ctx context.Context) ([]domain.PortForward, error) {
	var items []domain.PortForward
	err := s.db.WithContext(ctx).Preload("Node").Order("listen_port asc, id asc").Find(&items).Error
	return items, err
}

func (s *PortForwardStore) GetByID(ctx context.Context, id uint) (*domain.PortForward, error) {
	var item domain.PortForward
	err := s.db.WithContext(ctx).Preload("Node").First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *PortForwardStore) Create(ctx context.Context, item *domain.PortForward) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := reservePorts(tx, item, true); err != nil {
			return err
		}
		return tx.Omit("Node").Create(item).Error
	})
}

// Update moves the forward to a new tunnel port when its target changes. The
// node keeps serving its last known mapping until it polls again, and reusing
// the port would send new traffic to the old target in the meantime. Columns in
// keep stay as they are in the database.
func (s *PortForwardStore) Update(ctx context.Context, item *domain.PortForward, keep ...string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current domain.PortForward
		err := tx.First(&current, item.ID).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := reservePorts(tx, item, targetChanged(current, *item)); err != nil {
			return err
		}
		return tx.Omit(append(keep, "Node", "created_at")...).Save(item).Error
	})
}

func (s *PortForwardStore) Delete(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := deleteStartPageLink(tx, id); err != nil {
			return err
		}
		return deleteRow(tx, &domain.PortForward{}, id, "port_forward_id")
	})
}

func targetChanged(a, b domain.PortForward) bool {
	sameNode := (a.NodeID == nil && b.NodeID == nil) || (a.NodeID != nil && b.NodeID != nil && *a.NodeID == *b.NodeID)
	return !sameNode || a.TargetHost != b.TargetHost || a.TargetPort != b.TargetPort || a.PortCount != b.PortCount || a.Protocol != b.Protocol
}

func reservePorts(tx *gorm.DB, item *domain.PortForward, newTunnelPort bool) error {
	var others []domain.PortForward
	if err := tx.Where("id <> ?", item.ID).Find(&others).Error; err != nil {
		return err
	}
	for _, other := range others {
		if item.Overlaps(other) {
			return &PortConflictError{Name: other.Name, ByHostname: item.Game == games.MinecraftJava && other.Game == games.MinecraftJava}
		}
	}
	if !newTunnelPort {
		return nil
	}
	port, ok := freeTunnelPort(others, item.TunnelPort, item.PortCount)
	if !ok {
		return ErrTunnelPortsExhausted
	}
	item.TunnelPort = port
	return nil
}

func freeTunnelPort(others []domain.PortForward, previous, count int) (int, bool) {
	slots := tunnelPortLast - tunnelPortFirst + 1 - count + 1
	if slots <= 0 {
		return 0, false
	}
	offset := rand.IntN(slots)
	for i := range slots {
		start := tunnelPortFirst + (offset+i)%slots
		if start < previous+count && previous < start+count {
			continue
		}
		free := true
		for _, other := range others {
			if start < other.TunnelPort+other.PortCount && other.TunnelPort < start+count {
				free = false
				break
			}
		}
		if free {
			return start, true
		}
	}
	return 0, false
}
