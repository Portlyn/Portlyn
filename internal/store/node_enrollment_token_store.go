package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type NodeEnrollmentTokenStore struct {
	db *gorm.DB
}

func NewNodeEnrollmentTokenStore(db *gorm.DB) *NodeEnrollmentTokenStore {
	return &NodeEnrollmentTokenStore{db: db}
}

func (s *NodeEnrollmentTokenStore) List(ctx context.Context) ([]domain.NodeEnrollmentToken, error) {
	var items []domain.NodeEnrollmentToken
	err := s.db.WithContext(ctx).Order("created_at desc").Find(&items).Error
	return items, err
}

func (s *NodeEnrollmentTokenStore) Create(ctx context.Context, item *domain.NodeEnrollmentToken) error {
	return s.db.WithContext(ctx).Create(item).Error
}

func (s *NodeEnrollmentTokenStore) GetByID(ctx context.Context, id uint) (*domain.NodeEnrollmentToken, error) {
	var item domain.NodeEnrollmentToken
	err := s.db.WithContext(ctx).First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *NodeEnrollmentTokenStore) GetByHash(ctx context.Context, tokenHash string) (*domain.NodeEnrollmentToken, error) {
	var item domain.NodeEnrollmentToken
	err := s.db.WithContext(ctx).Where("token_hash = ?", tokenHash).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// RecordAttempt keeps why a machine was turned away. An empty reason clears it.
func (s *NodeEnrollmentTokenStore) RecordAttempt(ctx context.Context, id uint, name, reason string, at time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.NodeEnrollmentToken{}).Where("id = ?", id).
		UpdateColumns(map[string]any{"last_attempt_at": at, "last_attempt_name": name, "last_attempt_error": reason}).Error
}

// DeleteUnusedForNode withdraws earlier commands that let a machine take the
// place of the node.
func (s *NodeEnrollmentTokenStore) DeleteUnusedForNode(ctx context.Context, nodeID uint) error {
	return s.db.WithContext(ctx).Where("node_id = ? AND used_at IS NULL", nodeID).Delete(&domain.NodeEnrollmentToken{}).Error
}

func (s *NodeEnrollmentTokenStore) Update(ctx context.Context, item *domain.NodeEnrollmentToken) error {
	return s.db.WithContext(ctx).Save(item).Error
}

func (s *NodeEnrollmentTokenStore) Delete(ctx context.Context, id uint) error {
	result := s.db.WithContext(ctx).Delete(&domain.NodeEnrollmentToken{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
