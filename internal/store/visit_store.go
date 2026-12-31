package store

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

// VisitSeenInterval is how often a visit in use is written at most.
const VisitSeenInterval = time.Minute

// VisitStore keeps shared links and everybody who is in a service.
type VisitStore struct {
	db *gorm.DB
}

func NewVisitStore(db *gorm.DB) *VisitStore {
	return &VisitStore{db: db}
}

func (s *VisitStore) CreateLink(ctx context.Context, link *domain.SharedLink) error {
	return s.db.WithContext(ctx).Create(link).Error
}

func openLinks(db *gorm.DB, now time.Time) *gorm.DB {
	return db.Where("ended_at IS NULL AND (expires_at IS NULL OR expires_at > ?)", now)
}

// Links lists the links of a service that have not ended, the newest first.
func (s *VisitStore) Links(ctx context.Context, serviceID uint, now time.Time) ([]domain.SharedLink, error) {
	links := []domain.SharedLink{}
	err := openLinks(s.db.WithContext(ctx), now).Where("service_id = ?", serviceID).Order("id desc").Find(&links).Error
	return links, err
}

func (s *VisitStore) LinkByToken(ctx context.Context, serviceID uint, token string, now time.Time) (*domain.SharedLink, error) {
	var link domain.SharedLink
	err := openLinks(s.db.WithContext(ctx), now).Where("service_id = ? AND token_hash = ?", serviceID, hashLoginToken(token)).First(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &link, nil
}

// UseLink counts a use and starts the visit together with it, so that a link
// never lets in more people than it should and ending it catches all of them.
func (s *VisitStore) UseLink(ctx context.Context, linkID uint, visit *domain.Visit, now time.Time) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := openLinks(tx.Model(&domain.SharedLink{}), now).
			Where("id = ? AND (max_uses = 0 OR uses < max_uses)", linkID).
			Updates(map[string]any{"uses": gorm.Expr("uses + 1"), "last_used_at": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrAlreadyUsed
		}
		return tx.Create(visit).Error
	})
}

// EndLink ends a link and the visits of everybody who came in with it.
func (s *VisitStore) EndLink(ctx context.Context, serviceID, id uint, now time.Time) (*domain.SharedLink, error) {
	var link domain.SharedLink
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := openLinks(tx.Model(&domain.SharedLink{}), now).Where("id = ? AND service_id = ?", id, serviceID).Update("ended_at", now)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		if err := tx.Model(&domain.Visit{}).Where("link_id = ? AND ended_at IS NULL", id).Update("ended_at", now).Error; err != nil {
			return err
		}
		return tx.First(&link, id).Error
	})
	if err != nil {
		return nil, err
	}
	return &link, nil
}

func (s *VisitStore) Start(ctx context.Context, visit *domain.Visit) error {
	return s.db.WithContext(ctx).Create(visit).Error
}

// currentVisits leaves out visits with an account whose session is over, and
// those with a device, key or certificate that does not count any more.
func currentVisits(db *gorm.DB, now time.Time) *gorm.DB {
	return db.Where("ended_at IS NULL AND expires_at > ?", now).
		Where("(session_id IS NULL OR session_id IN (SELECT id FROM sessions WHERE revoked_at IS NULL AND expires_at > ?))", now).
		Where("(method <> ? OR source_id IN (SELECT id FROM clients WHERE enabled = ?))", domain.VisitMethodDevice, true).
		Where("(method <> ? OR source_id IN (SELECT id FROM service_keys WHERE expires_at IS NULL OR expires_at > ?))", domain.VisitMethodKey, now).
		Where("(method <> ? OR source_id IN (SELECT id FROM client_certificates WHERE revoked_at IS NULL AND expires_at > ?))", domain.VisitMethodCertificate, now)
}

func (s *VisitStore) Get(ctx context.Context, serviceID uint, id string, now time.Time) (*domain.Visit, error) {
	var visit domain.Visit
	err := currentVisits(s.db.WithContext(ctx), now).Where("id = ? AND service_id = ?", id, serviceID).First(&visit).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &visit, nil
}

// List returns who is in a service, the last seen first.
func (s *VisitStore) List(ctx context.Context, serviceID uint, limit int, now time.Time) ([]domain.Visit, error) {
	visits := []domain.Visit{}
	err := currentVisits(s.db.WithContext(ctx), now).Where("service_id = ?", serviceID).Order("last_seen_at desc, id asc").Limit(limit).Find(&visits).Error
	return visits, err
}

// Remaining returns those of the given visits that have not ended. They have
// open requests, so they count as seen.
func (s *VisitStore) Remaining(ctx context.Context, ids []string, now time.Time) ([]string, error) {
	var remaining []string
	for batch := range slices.Chunk(ids, 500) {
		var found []domain.Visit
		if err := currentVisits(s.db.WithContext(ctx), now).Select("id", "last_seen_at").Where("id IN ?", batch).Find(&found).Error; err != nil {
			return nil, err
		}
		var unseen []string
		for _, visit := range found {
			remaining = append(remaining, visit.ID)
			if now.Sub(visit.LastSeenAt) >= VisitSeenInterval {
				unseen = append(unseen, visit.ID)
			}
		}
		if len(unseen) > 0 {
			if err := s.db.WithContext(ctx).Model(&domain.Visit{}).Where("id IN ? AND last_seen_at < ?", unseen, now).Update("last_seen_at", now).Error; err != nil {
				slog.Warn("open visits could not be updated", "error", err)
			}
		}
	}
	return remaining, nil
}

// Seen notes that a visit is in use, and from where.
func (s *VisitStore) Seen(ctx context.Context, id, remoteAddr, country string, now time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.Visit{}).
		Where("id = ? AND ended_at IS NULL AND last_seen_at <= ?", id, now.Add(-VisitSeenInterval)).
		Updates(map[string]any{"last_seen_at": now, "remote_addr": remoteAddr, "country": country}).Error
}

// StartOrSee is for visits whose ID follows from the session, the device, the
// key or the certificate.
func (s *VisitStore) StartOrSee(ctx context.Context, visit *domain.Visit) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		Where:     clause.Where{Exprs: []clause.Expression{gorm.Expr("service_visits.last_seen_at <= ?", visit.LastSeenAt.Add(-VisitSeenInterval))}},
		DoUpdates: clause.AssignmentColumns([]string{"user_id", "source_name", "email", "remote_addr", "user_agent", "country", "last_seen_at", "expires_at"}),
	}).Create(visit).Error
}

func (s *VisitStore) End(ctx context.Context, id string, now time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.Visit{}).Where("id = ? AND ended_at IS NULL", id).Update("ended_at", now).Error
}

// Clean removes links and visits that are over. Nobody gets in with a visit
// that is not there.
func (s *VisitStore) Clean(ctx context.Context, now time.Time) error {
	const over = "ended_at IS NOT NULL OR expires_at <= ? OR service_id NOT IN (SELECT id FROM services)"
	if err := s.db.WithContext(ctx).Where(over, now).Delete(&domain.SharedLink{}).Error; err != nil {
		return err
	}
	return s.db.WithContext(ctx).
		Where(over+" OR (session_id IS NOT NULL AND session_id NOT IN (SELECT id FROM sessions WHERE revoked_at IS NULL))", now).
		Delete(&domain.Visit{}).Error
}
