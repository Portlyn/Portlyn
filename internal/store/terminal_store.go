package store

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

type TerminalStore struct {
	db *gorm.DB
}

func NewTerminalStore(db *gorm.DB) *TerminalStore {
	return &TerminalStore{db: db}
}

// ListSessions returns the open sessions, all of them without a service.
func (s *TerminalStore) ListSessions(ctx context.Context, serviceID uint) ([]domain.TerminalSession, error) {
	items := []domain.TerminalSession{}
	query := s.db.WithContext(ctx).Order("started_at desc, id desc")
	if serviceID != 0 {
		query = query.Where("service_id = ?", serviceID)
	}
	return items, query.Find(&items).Error
}

func (s *TerminalStore) CountSessions(ctx context.Context, userID uint) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.TerminalSession{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func (s *TerminalStore) CreateSession(ctx context.Context, item *domain.TerminalSession) error {
	return s.db.WithContext(ctx).Create(item).Error
}

// SetTarget notes where a session ended up and as whom.
func (s *TerminalStore) SetTarget(ctx context.Context, id uint, target, login string) error {
	return s.db.WithContext(ctx).Model(&domain.TerminalSession{}).Where("id = ?", id).Updates(map[string]any{"target": target, "login": login}).Error
}

// TouchSession keeps a session in the list. It returns false once the session
// has to end.
func (s *TerminalStore) TouchSession(ctx context.Context, id uint, now time.Time) (bool, error) {
	result := s.db.WithContext(ctx).Model(&domain.TerminalSession{}).Where("id = ? AND end_requested = ?", id, false).Update("seen_at", now)
	return result.RowsAffected > 0, result.Error
}

func (s *TerminalStore) RequestEnd(ctx context.Context, id uint) error {
	result := s.db.WithContext(ctx).Model(&domain.TerminalSession{}).Where("id = ?", id).Update("end_requested", true)
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrNotFound
	}
	return result.Error
}

// DeleteSession tells whether this call removed the session, so that its end is
// logged once.
func (s *TerminalStore) DeleteSession(ctx context.Context, id uint) (bool, error) {
	result := s.db.WithContext(ctx).Delete(&domain.TerminalSession{}, id)
	return result.RowsAffected > 0, result.Error
}

// AbandonedSessions belong to a hub that is gone.
func (s *TerminalStore) AbandonedSessions(ctx context.Context, before time.Time) ([]domain.TerminalSession, error) {
	var items []domain.TerminalSession
	return items, s.db.WithContext(ctx).Where("seen_at < ?", before).Find(&items).Error
}

func (s *TerminalStore) HostKeys(ctx context.Context, serviceID uint) ([]domain.ServiceHostKey, error) {
	items := []domain.ServiceHostKey{}
	return items, s.db.WithContext(ctx).Where("service_id = ?", serviceID).Order("target").Find(&items).Error
}

func (s *TerminalStore) HostKey(ctx context.Context, serviceID uint, target string) (*domain.ServiceHostKey, error) {
	var item domain.ServiceHostKey
	err := s.db.WithContext(ctx).First(&item, "service_id = ? AND target = ?", serviceID, target).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// SaveHostKey remembers a key unless another one was confirmed for the same
// target in the meantime. It returns the key that counts, and forgets those of
// targets that the service does not have any more.
func (s *TerminalStore) SaveHostKey(ctx context.Context, item domain.ServiceHostKey, targets []string) (*domain.ServiceHostKey, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("service_id = ? AND target NOT IN ?", item.ServiceID, append([]string{item.Target}, targets...)).Delete(&domain.ServiceHostKey{}).Error; err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&item).Error
	})
	if err != nil {
		return nil, err
	}
	return s.HostKey(ctx, item.ServiceID, item.Target)
}

// DeleteHostKeys forgets the key of one target, or of all without one.
func (s *TerminalStore) DeleteHostKeys(ctx context.Context, serviceID uint, target string) error {
	query := s.db.WithContext(ctx).Where("service_id = ?", serviceID)
	if target != "" {
		query = query.Where("target = ?", target)
	}
	result := query.Delete(&domain.ServiceHostKey{})
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrNotFound
	}
	return result.Error
}
