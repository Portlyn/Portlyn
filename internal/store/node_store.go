package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var errEnrollmentTokenClaimed = errors.New("enrollment token already claimed")

type NodeStore struct {
	db *gorm.DB
}

func NewNodeStore(db *gorm.DB) *NodeStore {
	return &NodeStore{db: db}
}

func (s *NodeStore) List(ctx context.Context) ([]domain.Node, error) {
	var nodes []domain.Node
	err := s.db.WithContext(ctx).Order("id asc").Find(&nodes).Error
	return nodes, err
}

func (s *NodeStore) Create(ctx context.Context, node *domain.Node) error {
	return s.db.WithContext(ctx).Create(node).Error
}

// Claims the token and saves the node in one transaction: a failure leaves the
// token usable and no partial node behind. A node with an ID takes the place of
// the existing one. finalize runs once the node has an ID. Returns false if a
// single-use token was already claimed.
func (s *NodeStore) EnrollWithToken(ctx context.Context, node *domain.Node, tokenID uint, singleUse bool, usedAt time.Time, finalize func(*domain.Node)) (bool, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if singleUse {
			result := tx.Model(&domain.NodeEnrollmentToken{}).
				Where("id = ? AND active = ? AND used_at IS NULL", tokenID, true).
				Updates(map[string]any{"active": false, "used_at": usedAt})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return errEnrollmentTokenClaimed
			}
		}
		if node.ID == 0 {
			if err := createOrAdopt(tx, node); err != nil {
				return err
			}
		} else if err := updateNode(tx, node); err != nil {
			return err
		}
		if finalize != nil {
			finalize(node)
			if err := tx.Save(node).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, errEnrollmentTokenClaimed) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (s *NodeStore) Count(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.Node{}).Count(&count).Error
	return count, err
}

func (s *NodeStore) GetByID(ctx context.Context, id uint) (*domain.Node, error) {
	var node domain.Node
	err := s.db.WithContext(ctx).First(&node, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &node, nil
}

func (s *NodeStore) FindByName(ctx context.Context, name string) (*domain.Node, error) {
	var nodes []domain.Node
	if err := s.db.WithContext(ctx).Where("name = ?", name).Limit(2).Find(&nodes).Error; err != nil {
		return nil, err
	}
	switch len(nodes) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return &nodes[0], nil
	default:
		return nil, ErrConflict
	}
}

func (s *NodeStore) GetByHeartbeatTokenHash(ctx context.Context, tokenHash string) (*domain.Node, error) {
	var node domain.Node
	err := s.db.WithContext(ctx).Where("heartbeat_token_hash = ?", tokenHash).First(&node).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &node, nil
}

func (s *NodeStore) Update(ctx context.Context, node *domain.Node) error {
	return updateNode(s.db.WithContext(ctx), node)
}

func updateNode(db *gorm.DB, node *domain.Node) error {
	result := db.Model(&domain.Node{}).
		Where("id = ?", node.ID).
		Select("*").
		Omit("id", "created_at").
		Updates(node)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *NodeStore) RecordHeartbeatFailure(ctx context.Context, id uint, ip string, code int, reason string, at time.Time) error {
	result := s.db.WithContext(ctx).Model(&domain.Node{}).
		Where("id = ?", id).
		UpdateColumns(map[string]any{
			"last_heartbeat_ip":    ip,
			"last_heartbeat_code":  code,
			"last_heartbeat_error": reason,
			"heartbeat_failed_at":  at,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *NodeStore) UpdateHeartbeat(ctx context.Context, node *domain.Node) error {
	node.UpdatedAt = time.Now().UTC()
	result := s.db.WithContext(ctx).Model(&domain.Node{}).
		Where("id = ?", node.ID).
		UpdateColumns(map[string]any{
			"last_heartbeat_at":    node.LastHeartbeatAt,
			"last_seen_at":         node.LastSeenAt,
			"status":               node.Status,
			"last_heartbeat_ip":    node.LastHeartbeatIP,
			"last_heartbeat_code":  node.LastHeartbeatCode,
			"last_heartbeat_error": node.LastHeartbeatError,
			"heartbeat_failed_at":  node.HeartbeatFailedAt,
			"heartbeat_version":    node.HeartbeatVersion,
			"version":              node.Version,
			"load":                 node.Load,
			"bandwidth_in_kbps":    node.BandwidthInKbps,
			"bandwidth_out_kbps":   node.BandwidthOutKbps,
			"wg_last_handshake":    node.WGLastHandshake,
			"wg_rx_bytes":          node.WGRxBytes,
			"wg_tx_bytes":          node.WGTxBytes,
			"tunnel_status":        node.TunnelStatus,
			"local_networks":       node.LocalNetworks,
			"platform":             node.Platform,
			"updated_at":           node.UpdatedAt,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *NodeStore) Delete(ctx context.Context, id uint) error {
	db := s.db.WithContext(ctx)
	if err := inUse(db, &domain.Service{}, "name", "node_id", id); err != nil {
		return err
	}
	if err := targetsInUse(db, id); err != nil {
		return err
	}
	if err := inUse(db, &domain.PortForward{}, "name", "node_id", id); err != nil {
		return err
	}
	if err := inUse(db, &domain.NamedNetwork{}, "name", "node_id", id); err != nil {
		return err
	}
	return deleteRow(db, &domain.Node{}, id, "node_id", &domain.NodeEnrollmentToken{}, &domain.NodeAddress{}, &domain.ContainerHost{})
}
