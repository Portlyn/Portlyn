package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type ServiceKeyStore struct {
	db *gorm.DB
}

func NewServiceKeyStore(db *gorm.DB) *ServiceKeyStore {
	return &ServiceKeyStore{db: db}
}

func (s *ServiceKeyStore) Create(ctx context.Context, item *domain.ServiceKey) error {
	return s.db.WithContext(ctx).Create(item).Error
}

func (s *ServiceKeyStore) ListByServiceID(ctx context.Context, serviceID uint) ([]domain.ServiceKey, error) {
	var items []domain.ServiceKey
	err := s.db.WithContext(ctx).Where("service_id = ?", serviceID).Order("id desc").Find(&items).Error
	return items, err
}

func (s *ServiceKeyStore) FindByPrefix(ctx context.Context, prefix string) (*domain.ServiceKey, error) {
	var item domain.ServiceKey
	err := s.db.WithContext(ctx).Where("prefix = ?", prefix).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// Delete returns the key, so its name can be written down.
func (s *ServiceKeyStore) Delete(ctx context.Context, serviceID, id uint) (*domain.ServiceKey, error) {
	var item domain.ServiceKey
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("service_id = ?", serviceID).First(&item, id).Error; err != nil {
			return err
		}
		return tx.Delete(&item).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *ServiceKeyStore) TouchLastUsed(ctx context.Context, id uint, at time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.ServiceKey{}).Where("id = ?", id).Update("last_used_at", at.UTC()).Error
}
