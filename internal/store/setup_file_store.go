package store

import (
	"context"
	"slices"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

// Any number that no other lock of the hub uses.
const setupLockKey = 7_241_902_024

type SetupFileStore struct {
	db *gorm.DB
}

func NewSetupFileStore(db *gorm.DB) *SetupFileStore {
	return &SetupFileStore{db: db}
}

// Lock lets only one hub at a time apply a setup, until the transaction ends.
func (s *SetupFileStore) Lock(ctx context.Context) error {
	if s.db.Name() != "postgres" {
		return nil
	}
	return s.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(?)", setupLockKey).Error
}

func (s *SetupFileStore) List(ctx context.Context) ([]domain.SetupFileEntry, error) {
	var items []domain.SetupFileEntry
	err := s.db.WithContext(ctx).Order("section, target_id, key").Find(&items).Error
	return items, err
}

// Find returns the file an entry comes from, or nothing.
func (s *SetupFileStore) Find(ctx context.Context, section string, id uint) (string, error) {
	var items []domain.SetupFileEntry
	err := s.db.WithContext(ctx).Where("section = ? AND target_id = ?", section, id).Limit(1).Find(&items).Error
	if err != nil || len(items) == 0 {
		return "", err
	}
	return items[0].File, nil
}

// Replace reports whether something changed.
func (s *SetupFileStore) Replace(ctx context.Context, items []domain.SetupFileEntry) (bool, error) {
	before, err := s.List(ctx)
	if err != nil {
		return false, err
	}
	for i := range before {
		before[i].ID = 0
	}
	if len(before) == len(items) && !slices.ContainsFunc(items, func(item domain.SetupFileEntry) bool { return !slices.Contains(before, item) }) {
		return false, nil
	}
	return true, s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("1 = 1").Delete(&domain.SetupFileEntry{}).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		return tx.Create(&items).Error
	})
}
