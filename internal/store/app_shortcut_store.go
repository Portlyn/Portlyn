package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

// AppShortcutStore remembers which apps people pinned and opened last.
type AppShortcutStore struct{ db *gorm.DB }

func NewAppShortcutStore(db *gorm.DB) *AppShortcutStore { return &AppShortcutStore{db: db} }

func (s *AppShortcutStore) ByService(ctx context.Context, userID uint) (map[uint]domain.AppShortcut, error) {
	var items []domain.AppShortcut
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Find(&items).Error; err != nil {
		return nil, err
	}
	byService := make(map[uint]domain.AppShortcut, len(items))
	for _, item := range items {
		byService[item.ServiceID] = item
	}
	return byService, nil
}

func (s *AppShortcutStore) Pin(ctx context.Context, userID, serviceID uint, pinned bool) error {
	return s.save(ctx, domain.AppShortcut{UserID: userID, ServiceID: serviceID, Pinned: pinned}, "pinned")
}

func (s *AppShortcutStore) Opened(ctx context.Context, userID, serviceID uint, at time.Time) error {
	return s.save(ctx, domain.AppShortcut{UserID: userID, ServiceID: serviceID, OpenedAt: &at}, "opened_at")
}

func (s *AppShortcutStore) save(ctx context.Context, item domain.AppShortcut, column string) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "service_id"}},
		DoUpdates: clause.AssignmentColumns([]string{column}),
	}).Create(&item).Error
}
