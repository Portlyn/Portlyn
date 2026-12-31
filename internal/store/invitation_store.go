package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type InvitationStore struct {
	db *gorm.DB
}

func NewInvitationStore(db *gorm.DB) *InvitationStore {
	return &InvitationStore{db: db}
}

// Create refuses a second open invitation for the same address. One that ran
// out is replaced.
func (s *InvitationStore) Create(ctx context.Context, item *domain.Invitation, now time.Time) error {
	item.ExpiresAt = item.ExpiresAt.UTC()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if item.Email != "" {
			if err := tx.Where("email = ? AND expires_at <= ?", item.Email, now.UTC()).Delete(&domain.Invitation{}).Error; err != nil {
				return err
			}
			var open int64
			if err := tx.Model(&domain.Invitation{}).Where("email = ?", item.Email).Count(&open).Error; err != nil {
				return err
			}
			if open > 0 {
				return ErrConflict
			}
		}
		return tx.Create(item).Error
	})
}

func (s *InvitationStore) List(ctx context.Context) ([]domain.Invitation, error) {
	var items []domain.Invitation
	err := s.db.WithContext(ctx).Order("id desc").Find(&items).Error
	return items, err
}

func (s *InvitationStore) GetByID(ctx context.Context, id uint) (*domain.Invitation, error) {
	return s.first(s.db.WithContext(ctx).Where("id = ?", id))
}

// GetOpen finds the invitation behind a link.
func (s *InvitationStore) GetOpen(ctx context.Context, tokenHash string, now time.Time) (*domain.Invitation, error) {
	return s.first(s.db.WithContext(ctx).Where("token_hash = ? AND expires_at > ?", tokenHash, now.UTC()))
}

func (s *InvitationStore) getOpenByEmail(ctx context.Context, email string, now time.Time) (*domain.Invitation, error) {
	return s.first(s.db.WithContext(ctx).Where("email = ? AND expires_at > ?", strings.ToLower(strings.TrimSpace(email)), now.UTC()))
}

func (s *InvitationStore) first(query *gorm.DB) (*domain.Invitation, error) {
	var item domain.Invitation
	err := query.First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// Renew replaces the link, the old one stops working.
func (s *InvitationStore) Renew(ctx context.Context, item *domain.Invitation) error {
	result := s.db.WithContext(ctx).Model(&domain.Invitation{}).Where("id = ?", item.ID).
		Updates(map[string]any{"token_hash": item.TokenHash, "expires_at": item.ExpiresAt.UTC(), "created_by_id": item.CreatedByID})
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrNotFound
	}
	return result.Error
}

func (s *InvitationStore) Delete(ctx context.Context, id uint) error {
	result := s.db.WithContext(ctx).Delete(&domain.Invitation{}, id)
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrNotFound
	}
	return result.Error
}

// Accept turns an invitation into an account. The invitation is removed first,
// so of two people with the same link only one gets in. Nothing is kept when
// any step fails, the link then still works.
func (s *InvitationStore) Accept(ctx context.Context, invitation *domain.Invitation, user *domain.User, credential *domain.UserCredential, now time.Time) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return acceptInvitation(tx, invitation, user, credential, now)
	})
}

func acceptInvitation(tx *gorm.DB, invitation *domain.Invitation, user *domain.User, credential *domain.UserCredential, now time.Time) error {
	result := tx.Where("id = ? AND token_hash = ? AND expires_at > ?", invitation.ID, invitation.TokenHash, now.UTC()).Delete(&domain.Invitation{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	var taken int64
	if err := tx.Model(&domain.User{}).Where("lower(email) = ?", strings.ToLower(user.Email)).Count(&taken).Error; err != nil {
		return err
	}
	if taken > 0 {
		return ErrConflict
	}
	if err := tx.Create(user).Error; err != nil {
		return err
	}
	if credential != nil {
		credential.UserID = user.ID
		if err := tx.Create(credential).Error; err != nil {
			return err
		}
	}
	var groupIDs []uint
	if len(invitation.GroupIDs) > 0 {
		if err := tx.Model(&domain.Group{}).Where("id IN ?", []uint(invitation.GroupIDs)).Pluck("id", &groupIDs).Error; err != nil {
			return err
		}
	}
	for _, groupID := range groupIDs {
		if err := tx.Create(&domain.GroupMembership{GroupID: groupID, UserID: user.ID}).Error; err != nil {
			return err
		}
	}
	return letIntoServices(tx, invitation.ServiceIDs, user.ID)
}

// letIntoServices skips what was opened to more people or is gone since.
func letIntoServices(tx *gorm.DB, serviceIDs []uint, userID uint) error {
	if len(serviceIDs) == 0 {
		return nil
	}
	var services []domain.Service
	if err := tx.Preload("ServiceGroups").Where("id IN ?", serviceIDs).Find(&services).Error; err != nil {
		return err
	}
	for _, service := range services {
		if policy, method, _, _ := effectiveAccessForService(service); !policy.LimitedToPeople(method) {
			continue
		}
		if _, err := setPerson(tx, service.ID, userID, true); err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
	}
	return nil
}
