package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
	"portlyn/internal/secureconfig"
)

type SignInProviderStore struct {
	db      *gorm.DB
	secrets [][]byte
}

func NewSignInProviderStore(db *gorm.DB, encryptionSecrets []string) *SignInProviderStore {
	s := &SignInProviderStore{db: db}
	for _, value := range encryptionSecrets {
		if value = strings.TrimSpace(value); value != "" {
			s.secrets = append(s.secrets, []byte(value))
		}
	}
	return s
}

func (s *SignInProviderStore) List(ctx context.Context) ([]domain.SignInProvider, error) {
	var items []domain.SignInProvider
	if err := s.db.WithContext(ctx).Order("id").Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		if err := s.decrypt(&items[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func (s *SignInProviderStore) GetByID(ctx context.Context, id uint) (*domain.SignInProvider, error) {
	var item domain.SignInProvider
	err := s.db.WithContext(ctx).First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, s.decrypt(&item)
}

func (s *SignInProviderStore) NameTaken(ctx context.Context, name string, except uint) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.SignInProvider{}).Where("lower(name) = ? AND id <> ?", strings.ToLower(name), except).Count(&count).Error
	return count > 0, err
}

func (s *SignInProviderStore) Save(ctx context.Context, item *domain.SignInProvider) error {
	stored := *item
	if len(s.secrets) > 0 && !secureconfig.IsEncryptedValue(stored.ClientSecret) {
		encrypted, err := secureconfig.EncryptStringV2(s.secrets[0], stored.ClientSecret)
		if err != nil {
			return err
		}
		stored.ClientSecret = encrypted
	}
	if err := s.db.WithContext(ctx).Save(&stored).Error; err != nil {
		return err
	}
	item.ID, item.CreatedAt, item.UpdatedAt = stored.ID, stored.CreatedAt, stored.UpdatedAt
	return nil
}

// UpdateColumns changes what a sign-in learned, without touching settings that an
// admin may be saving at the same time.
func (s *SignInProviderStore) UpdateColumns(ctx context.Context, id uint, values map[string]any) error {
	return s.db.WithContext(ctx).Model(&domain.SignInProvider{}).Where("id = ?", id).UpdateColumns(values).Error
}

func (s *SignInProviderStore) decrypt(item *domain.SignInProvider) error {
	if !secureconfig.IsEncryptedValue(item.ClientSecret) {
		return nil
	}
	plain, err := secureconfig.DecryptStringAuto(s.secrets, item.ClientSecret)
	if err != nil {
		return fmt.Errorf("client secret of %s: %w", item.Name, err)
	}
	item.ClientSecret = plain
	return nil
}

// EncryptSecrets also covers the secret that an upgrade took from old settings.
func (s *SignInProviderStore) EncryptSecrets(ctx context.Context) (int, error) {
	var items []domain.SignInProvider
	if err := s.db.WithContext(ctx).Select("id", "client_secret").Find(&items).Error; err != nil || len(s.secrets) == 0 {
		return 0, err
	}
	updated := 0
	for _, item := range items {
		if item.ClientSecret == "" || secureconfig.IsEncryptedValue(item.ClientSecret) {
			continue
		}
		encrypted, err := secureconfig.EncryptStringV2(s.secrets[0], item.ClientSecret)
		if err != nil {
			return updated, err
		}
		if err := s.UpdateColumns(ctx, item.ID, map[string]any{"client_secret": encrypted}); err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

func (s *SignInProviderStore) HasIdentities(ctx context.Context, id uint) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.UserIdentity{}).Where("provider_id = ?", id).Count(&count).Error
	return count > 0, err
}

// Delete takes back what the provider gave, but keeps the accounts.
func (s *SignInProviderStore) Delete(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := providerInUse(tx, id); err != nil {
			return err
		}
		for _, model := range []any{&domain.Session{}, &domain.LoginToken{}} {
			if err := tx.Model(model).Where("provider_id = ?", id).UpdateColumn("provider_id", nil).Error; err != nil {
				return err
			}
		}
		return deleteRow(tx, &domain.SignInProvider{}, id, "provider_id", &domain.UserIdentity{}, &domain.GroupMembership{})
	})
}

func providerInUse(tx *gorm.DB, id uint) error {
	var names []string
	var services []domain.Service
	if err := tx.Select("name", "access_method_config").Where("access_method = ?", domain.AccessMethodOIDCOnly).Order("name").Find(&services).Error; err != nil {
		return err
	}
	for _, item := range services {
		if slices.Contains(domain.ProviderIDs(item.AccessMethodConfig), id) {
			names = append(names, item.Name)
		}
	}
	var groups []domain.ServiceGroup
	if err := tx.Select("name", "access_method_config").Where("access_method = ?", domain.AccessMethodOIDCOnly).Order("name").Find(&groups).Error; err != nil {
		return err
	}
	for _, item := range groups {
		if slices.Contains(domain.ProviderIDs(item.AccessMethodConfig), id) {
			names = append(names, item.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("%w by %s", ErrInUse, strings.Join(names, ", "))
}

func (s *SignInProviderStore) IdentityBySubject(ctx context.Context, providerID uint, subject string) (*domain.UserIdentity, error) {
	return s.identity(ctx, "provider_id = ? AND subject = ?", providerID, subject)
}

func (s *SignInProviderStore) IdentityOfUser(ctx context.Context, providerID, userID uint) (*domain.UserIdentity, error) {
	return s.identity(ctx, "provider_id = ? AND user_id = ?", providerID, userID)
}

func (s *SignInProviderStore) identity(ctx context.Context, query string, args ...any) (*domain.UserIdentity, error) {
	var item domain.UserIdentity
	err := s.db.WithContext(ctx).Where(query, args...).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *SignInProviderStore) IdentitiesOfUser(ctx context.Context, userID uint) ([]domain.UserIdentity, error) {
	var items []domain.UserIdentity
	err := s.db.WithContext(ctx).Where("user_id = ?", userID).Order("provider_id").Find(&items).Error
	return items, err
}

// ProviderNames lists for every account with a connection where it can sign in.
func (s *SignInProviderStore) ProviderNames(ctx context.Context) (map[uint][]string, error) {
	var rows []struct {
		UserID uint
		Name   string
	}
	err := s.db.WithContext(ctx).Model(&domain.UserIdentity{}).
		Select("user_identities.user_id, sign_in_providers.name").
		Joins("JOIN sign_in_providers ON sign_in_providers.id = user_identities.provider_id").
		Order("sign_in_providers.name").Scan(&rows).Error
	names := make(map[uint][]string, len(rows))
	for _, row := range rows {
		names[row.UserID] = append(names[row.UserID], row.Name)
	}
	return names, err
}

// InvitationFor finds the open invitation for an address.
func (s *SignInProviderStore) InvitationFor(ctx context.Context, email string, now time.Time) (*domain.Invitation, error) {
	return NewInvitationStore(s.db).getOpenByEmail(ctx, email, now)
}

func (s *SignInProviderStore) Connect(ctx context.Context, identity *domain.UserIdentity) error {
	return s.db.WithContext(ctx).Create(identity).Error
}

// Disconnect also takes back the groups that the provider gave.
func (s *SignInProviderStore) Disconnect(ctx context.Context, providerID, userID uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Where("provider_id = ? AND user_id = ?", providerID, userID).Delete(&domain.UserIdentity{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		if err := tx.Model(&domain.Session{}).Where("provider_id = ? AND user_id = ?", providerID, userID).UpdateColumn("provider_id", nil).Error; err != nil {
			return err
		}
		return tx.Where("provider_id = ? AND user_id = ?", providerID, userID).Delete(&domain.GroupMembership{}).Error
	})
}

// SignIn is what a sign-in through a provider changes.
type SignIn struct {
	User     *domain.User // created when it has no ID yet
	Columns  map[string]any
	Identity domain.UserIdentity
	// Invitation is used up by a new account.
	Invitation *domain.Invitation
	Groups     []uint
}

func (s *SignInProviderStore) Apply(ctx context.Context, change SignIn) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := keepLastAdmin(tx, change); err != nil {
			return err
		}
		now := time.Now().UTC()
		role, changed := change.Columns["role"]
		demoted := change.User.ID != 0 && changed && role != domain.RoleAdmin
		if change.User.ID == 0 && change.Invitation != nil {
			if err := acceptInvitation(tx, change.Invitation, change.User, nil, now); err != nil {
				return err
			}
		} else if change.User.ID == 0 {
			if err := tx.Create(change.User).Error; err != nil {
				return err
			}
		} else if len(change.Columns) > 0 {
			if err := tx.Model(&domain.User{}).Where("id = ?", change.User.ID).Updates(change.Columns).Error; err != nil {
				return err
			}
		}
		if demoted {
			if err := withdrawGrants(tx, change.User.ID, true, now); err != nil {
				return err
			}
		}
		identity := change.Identity
		identity.UserID = change.User.ID
		identity.LastUsedAt = &now
		if err := tx.Save(&identity).Error; err != nil {
			return err
		}
		return syncProviderGroups(tx, identity.ProviderID, identity.UserID, change.Groups)
	})
}

// keepLastAdmin asks again with the admins locked, two of them can lose the role
// at the same moment.
func keepLastAdmin(tx *gorm.DB, change SignIn) error {
	role, changes := change.Columns["role"]
	if change.User.ID == 0 || !changes || role == domain.RoleAdmin {
		return nil
	}
	var admins []uint
	if err := tx.Model(&domain.User{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("role = ? AND active = ?", domain.RoleAdmin, true).Order("id").Pluck("id", &admins).Error; err != nil {
		return err
	}
	if len(admins) == 1 && admins[0] == change.User.ID {
		change.User.Role = domain.RoleAdmin
		delete(change.Columns, "role")
	}
	return nil
}

// syncProviderGroups never touches memberships that an admin gave.
func syncProviderGroups(tx *gorm.DB, providerID, userID uint, groupIDs []uint) error {
	stale := tx.Where("provider_id = ? AND user_id = ?", providerID, userID)
	if len(groupIDs) > 0 {
		stale = stale.Where("group_id NOT IN ?", groupIDs)
	}
	if err := stale.Delete(&domain.GroupMembership{}).Error; err != nil {
		return err
	}
	for _, groupID := range groupIDs {
		membership := domain.GroupMembership{GroupID: groupID, UserID: userID, ProviderID: &providerID}
		if err := tx.Where("group_id = ? AND user_id = ?", groupID, userID).FirstOrCreate(&membership).Error; err != nil {
			return err
		}
	}
	return nil
}
