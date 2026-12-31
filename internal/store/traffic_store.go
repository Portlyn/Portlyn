package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

type TrafficStore struct {
	db *gorm.DB
}

func NewTrafficStore(db *gorm.DB) *TrafficStore {
	return &TrafficStore{db: db}
}

// Add puts new numbers on top of what this and other hubs counted before.
// Visitors replace the earlier record of the same hub.
func (s *TrafficStore) Add(ctx context.Context, hours []domain.TrafficHour, visitors []domain.TrafficVisitors) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for i := range hours {
			sums := map[string]any{}
			for column, value := range map[string]int64{
				"requests": hours[i].Requests, "errors": hours[i].Errors, "refused": hours[i].Refused, "bytes_in": hours[i].BytesIn, "bytes_out": hours[i].BytesOut,
			} {
				sums[column] = gorm.Expr("traffic_hours."+column+" + ?", value)
			}
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "hour"}, {Name: "kind"}, {Name: "target"}},
				DoUpdates: clause.Assignments(sums),
			}).Create(&hours[i]).Error; err != nil {
				return err
			}
		}
		for i := range visitors {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "day"}, {Name: "target"}, {Name: "hub"}},
				DoUpdates: clause.AssignmentColumns([]string{"sketch"}),
			}).Create(&visitors[i]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

const trafficSums = "CAST(SUM(requests) AS BIGINT) AS requests, CAST(SUM(errors) AS BIGINT) AS errors, CAST(SUM(refused) AS BIGINT) AS refused, CAST(SUM(bytes_in) AS BIGINT) AS bytes_in, CAST(SUM(bytes_out) AS BIGINT) AS bytes_out"

// Hours gives the numbers per hour for one service, or for all of them when
// target is empty. Requests that belong to no service are left out.
func (s *TrafficStore) Hours(ctx context.Context, target string, since time.Time) ([]domain.TrafficHour, error) {
	hours := []domain.TrafficHour{}
	query := s.db.WithContext(ctx).Model(&domain.TrafficHour{}).Select("hour, "+trafficSums).
		Where("hour >= ? AND kind = ? AND target <> ?", hourOf(since), domain.TrafficService, domain.TrafficUnknown)
	if target != "" {
		query = query.Where("target = ?", target)
	}
	err := query.Group("hour").Order("hour").Scan(&hours).Error
	return hours, err
}

// Targets sums up everything that has a name of its own since a moment.
func (s *TrafficStore) Targets(ctx context.Context, since time.Time) ([]domain.TrafficHour, error) {
	var sums []domain.TrafficHour
	err := s.db.WithContext(ctx).Model(&domain.TrafficHour{}).Select("kind, target, "+trafficSums).
		Where("hour >= ?", hourOf(since)).Group("kind, target").Order("kind, target").Scan(&sums).Error
	return sums, err
}

// Volume is all traffic of services and ports in bytes, also of requests that
// nobody was meant to answer.
func (s *TrafficStore) Volume(ctx context.Context, since time.Time) (int64, error) {
	var total int64
	err := s.db.WithContext(ctx).Model(&domain.TrafficHour{}).Select("CAST(COALESCE(SUM(bytes_in + bytes_out), 0) AS BIGINT)").
		Where("hour >= ? AND kind IN ?", hourOf(since), []string{domain.TrafficService, domain.TrafficPort}).Scan(&total).Error
	return total, err
}

func (s *TrafficStore) Visitors(ctx context.Context, target string, since time.Time) ([]domain.TrafficVisitors, error) {
	var rows []domain.TrafficVisitors
	err := s.db.WithContext(ctx).Where("day >= ? AND target = ?", since.Unix()/86400, target).Order("day, hub").Find(&rows).Error
	return rows, err
}

func (s *TrafficStore) DropBefore(ctx context.Context, before time.Time) error {
	if err := s.db.WithContext(ctx).Where("hour < ?", hourOf(before)).Delete(&domain.TrafficHour{}).Error; err != nil {
		return err
	}
	return s.db.WithContext(ctx).Where("day < ?", before.Unix()/86400).Delete(&domain.TrafficVisitors{}).Error
}

func hourOf(at time.Time) int64 {
	return at.Unix() / 3600
}
