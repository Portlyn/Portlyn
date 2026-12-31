package store

import (
	"context"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type LockdownStore struct {
	db *gorm.DB
}

func NewLockdownStore(db *gorm.DB) *LockdownStore {
	return &LockdownStore{db: db}
}

func (s *LockdownStore) Get(ctx context.Context) (domain.Lockdown, error) {
	var item domain.Lockdown
	err := s.db.WithContext(ctx).Limit(1).Find(&item, 1).Error
	return item, err
}

// Set changes nothing when the hub is in that state already, so the time and
// the name of the person who switched stay as they are.
func (s *LockdownStore) Set(ctx context.Context, active bool, by string) (item domain.Lockdown, changed bool, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Limit(1).Find(&item, 1).Error; err != nil {
			return err
		}
		if item.Active == active {
			return nil
		}
		item, changed = domain.Lockdown{ID: 1, Active: active, ChangedBy: by, ChangedAt: time.Now().UTC()}, true
		return tx.Save(&item).Error
	})
	return item, changed, err
}
