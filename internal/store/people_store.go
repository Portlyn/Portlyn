package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

// SetPerson lets a user into a service directly, or takes that back. It tells
// whether anything changed. The list is only replaced while it is still the one
// that was read, because several hubs can change it at the same time.
func (s *ServiceStore) SetPerson(ctx context.Context, serviceID, userID uint, allowed bool) (bool, error) {
	return setPerson(s.db.WithContext(ctx), serviceID, userID, allowed)
}

func setPerson(db *gorm.DB, serviceID, userID uint, allowed bool) (bool, error) {
	for range 10 {
		var stored []string
		if err := db.Model(&domain.Service{}).Where("id = ?", serviceID).Pluck("allowed_users", &stored).Error; err != nil {
			return false, err
		}
		if len(stored) == 0 {
			return false, ErrNotFound
		}
		var people domain.JSONUintSlice
		if err := people.Scan(stored[0]); err != nil {
			return false, err
		}
		if slices.Contains(people, userID) == allowed {
			return false, nil
		}
		if allowed {
			people = append(people, userID)
		} else {
			people = slices.DeleteFunc(people, func(id uint) bool { return id == userID })
		}
		result := db.Model(&domain.Service{}).Where("id = ? AND allowed_users = ?", serviceID, stored[0]).Update("allowed_users", people)
		if result.Error != nil {
			return false, result.Error
		}
		if result.RowsAffected > 0 {
			return true, nil
		}
	}
	return false, ErrStale
}

// forgetPerson removes a user from everything that names single people.
func forgetPerson(tx *gorm.DB, userID uint) error {
	var services []domain.Service
	if err := tx.Select("id", "allowed_users").Where("allowed_users NOT IN ('', '[]')").Find(&services).Error; err != nil {
		return err
	}
	for _, service := range services {
		if !slices.Contains(service.AllowedUsers, userID) {
			continue
		}
		if _, err := setPerson(tx, service.ID, userID, false); err != nil {
			return err
		}
	}
	var groups []domain.ServiceGroup
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Find(&groups).Error; err != nil {
		return err
	}
	for _, group := range groups {
		policy := group.DefaultAccessPolicy
		if !slices.Contains(policy.AllowedUsers, userID) {
			continue
		}
		policy.AllowedUsers = slices.DeleteFunc(policy.AllowedUsers, func(id uint) bool { return id == userID })
		if err := tx.Model(&domain.ServiceGroup{ID: group.ID}).Update("default_access_policy", policy).Error; err != nil {
			return err
		}
	}
	return forgetOnStartPages(tx, userID)
}

// WithdrawGrants ends what a user has handed out: API tokens and open
// invitations. With onlyAdmin the tokens of a viewer stay.
func (s *UserStore) WithdrawGrants(ctx context.Context, userID uint, onlyAdmin bool, now time.Time) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return withdrawGrants(tx, userID, onlyAdmin, now)
	})
}

func withdrawGrants(tx *gorm.DB, userID uint, onlyAdmin bool, now time.Time) error {
	tokens := tx.Model(&domain.APIToken{}).Where("created_by_id = ? AND revoked_at IS NULL", userID)
	if onlyAdmin {
		tokens = tokens.Where("role = ?", domain.RoleAdmin)
	}
	if err := tokens.Update("revoked_at", now.UTC()).Error; err != nil {
		return err
	}
	return tx.Where("created_by_id = ?", userID).Delete(&domain.Invitation{}).Error
}

type AccessRequestStore struct {
	db *gorm.DB
}

func NewAccessRequestStore(db *gorm.DB) *AccessRequestStore {
	return &AccessRequestStore{db: db}
}

const (
	maxOpenAccessRequests = 5
	accessRefusalLasts    = 7 * 24 * time.Hour
)

var ErrTooManyRequests = errors.New("too many open requests")

// Ask files a request. One that is open or was refused lately is returned as it is.
func (s *AccessRequestStore) Ask(ctx context.Context, userID, serviceID uint, now time.Time) (item *domain.AccessRequest, created bool, err error) {
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Requests of one person wait for each other, otherwise they could pass the limit together.
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Take(&domain.User{}, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		var known []domain.AccessRequest
		if err := tx.Where("user_id = ?", userID).Find(&known).Error; err != nil {
			return err
		}
		open := 0
		for i := range known {
			if known[i].RefusedAt == nil {
				open++
			}
			if known[i].ServiceID == serviceID {
				item = &known[i]
			}
		}
		if item != nil && (item.RefusedAt == nil || item.RefusedAt.After(now.Add(-accessRefusalLasts))) {
			return nil
		}
		if open >= maxOpenAccessRequests {
			return ErrTooManyRequests
		}
		if item != nil {
			if err := tx.Delete(item).Error; err != nil {
				return err
			}
		}
		item, created = &domain.AccessRequest{UserID: userID, ServiceID: serviceID, CreatedAt: now.UTC()}, true
		return tx.Create(item).Error
	})
	if err != nil {
		return nil, false, err
	}
	return item, created, nil
}

func (s *AccessRequestStore) ListByUser(ctx context.Context, userID uint, now time.Time) ([]domain.AccessRequest, error) {
	var items []domain.AccessRequest
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND (refused_at IS NULL OR refused_at > ?)", userID, now.Add(-accessRefusalLasts).UTC()).
		Order("id asc").Find(&items).Error
	return items, err
}

func (s *AccessRequestStore) ListOpen(ctx context.Context) ([]domain.AccessRequest, error) {
	var items []domain.AccessRequest
	err := s.db.WithContext(ctx).Where("refused_at IS NULL").Order("id asc").Find(&items).Error
	return items, err
}

func (s *AccessRequestStore) GetOpen(ctx context.Context, id uint) (*domain.AccessRequest, error) {
	var item domain.AccessRequest
	err := s.db.WithContext(ctx).Where("refused_at IS NULL").First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *AccessRequestStore) Refuse(ctx context.Context, id uint, now time.Time) error {
	result := s.db.WithContext(ctx).Model(&domain.AccessRequest{}).Where("id = ? AND refused_at IS NULL", id).Update("refused_at", now.UTC())
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrNotFound
	}
	return result.Error
}

func (s *AccessRequestStore) Delete(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Delete(&domain.AccessRequest{}, id).Error
}
