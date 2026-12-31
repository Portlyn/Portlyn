package store

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

// createOrAdopt lets a node take the place of one that was created before it
// connected, so that services which already point there work at once.
func createOrAdopt(tx *gorm.DB, node *domain.Node) error {
	var prepared domain.Node
	err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Where("name = ? AND last_seen_at IS NULL AND last_heartbeat_at IS NULL", node.Name).
		Where("heartbeat_token_hash = '' AND wg_public_key = '' AND tunnel_revoked_at IS NULL AND heartbeat_auth_mode <> 'mtls'").
		Order("id").First(&prepared).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return tx.Create(node).Error
	}
	if err != nil {
		return err
	}
	node.ID, node.CreatedAt = prepared.ID, prepared.CreatedAt
	node.AdvertisedSubnets = prepared.AdvertisedSubnets
	if node.Description == "" {
		node.Description = prepared.Description
	}
	return tx.Save(node).Error
}
