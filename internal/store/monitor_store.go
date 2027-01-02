package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

type MonitorStore struct {
	db *gorm.DB
}

func NewMonitorStore(db *gorm.DB) *MonitorStore {
	return &MonitorStore{db: db}
}

func (s *MonitorStore) States(ctx context.Context) ([]domain.MonitorState, error) {
	var states []domain.MonitorState
	err := s.db.WithContext(ctx).Find(&states).Error
	return states, err
}

// SaveRound stores the result of one round of checks and drops the states of
// everything that no longer exists.
func (s *MonitorStore) SaveRound(ctx context.Context, states []domain.MonitorState, hours []domain.UptimeHour, gone []uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(gone) > 0 {
			if err := tx.Delete(&domain.MonitorState{}, gone).Error; err != nil {
				return err
			}
		}
		for i := range states {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "kind"}, {Name: "target_id"}},
				DoUpdates: clause.AssignmentColumns([]string{"ok", "down", "failures", "since", "reason", "detail", "checked_at"}),
			}).Create(&states[i]).Error; err != nil {
				return err
			}
		}
		for _, hour := range hours {
			if err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "service_id"}, {Name: "hour"}},
				DoUpdates: clause.Assignments(map[string]any{
					"checks":     gorm.Expr("uptime_hours.checks + ?", hour.Checks),
					"failures":   gorm.Expr("uptime_hours.failures + ?", hour.Failures),
					"latency_ms": gorm.Expr("uptime_hours.latency_ms + ?", hour.LatencyMs),
				}),
			}).Create(&hour).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *MonitorStore) Uptime(ctx context.Context, serviceID uint, since time.Time) ([]domain.UptimeHour, error) {
	hours := []domain.UptimeHour{}
	err := s.db.WithContext(ctx).Where("service_id = ? AND hour >= ?", serviceID, since.Unix()/3600).Order("hour asc").Find(&hours).Error
	return hours, err
}

func (s *MonitorStore) DropUptimeBefore(ctx context.Context, before time.Time) error {
	return s.db.WithContext(ctx).
		Where("hour < ? OR service_id NOT IN (SELECT id FROM services)", before.Unix()/3600).
		Delete(&domain.UptimeHour{}).Error
}

// Lead makes sure that only one of several hubs checks and sends messages. The
// lease moves on when its holder has not renewed it in time.
func (s *MonitorStore) Lead(ctx context.Context, name, owner string, lease time.Duration) (bool, error) {
	now := time.Now().UTC()
	result := s.db.WithContext(ctx).Model(&domain.DistributedLock{}).
		Where("name = ? AND (owner = ? OR expires_at <= ?)", name, owner, now).
		Updates(map[string]any{"owner": owner, "expires_at": now.Add(lease)})
	if result.Error != nil || result.RowsAffected > 0 {
		return result.Error == nil, result.Error
	}
	created := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "name"}}, DoNothing: true}).
		Create(&domain.DistributedLock{Name: name, Owner: owner, ExpiresAt: now.Add(lease)})
	return created.Error == nil && created.RowsAffected > 0, created.Error
}

// Resign lets another hub lead at once.
func (s *MonitorStore) Resign(ctx context.Context, name, owner string) error {
	return s.db.WithContext(ctx).Where("name = ? AND owner = ?", name, owner).Delete(&domain.DistributedLock{}).Error
}
