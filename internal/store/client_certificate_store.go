package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
	"portlyn/internal/secureconfig"
)

type ClientCertificateStore struct {
	db      *gorm.DB
	secrets [][]byte
	// Signing is held while the first authority is made, so that there is only one.
	Signing sync.Mutex
}

func NewClientCertificateStore(db *gorm.DB, secrets []string) *ClientCertificateStore {
	s := &ClientCertificateStore{db: db}
	for _, secret := range secrets {
		if trimmed := strings.TrimSpace(secret); trimmed != "" {
			s.secrets = append(s.secrets, []byte(trimmed))
		}
	}
	return s
}

func (s *ClientCertificateStore) encrypt(value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if len(s.secrets) == 0 {
		return "", errors.New("no key to encrypt with")
	}
	return secureconfig.EncryptStringV2(s.secrets[0], value)
}

func (s *ClientCertificateStore) decrypt(value string) (string, error) {
	return secureconfig.DecryptStringAuto(s.secrets, value)
}

// Authorities lists the newest first.
func (s *ClientCertificateStore) Authorities(ctx context.Context) ([]domain.ClientAuthority, error) {
	var items []domain.ClientAuthority
	err := s.db.WithContext(ctx).Order("id desc").Find(&items).Error
	return items, err
}

func (s *ClientCertificateStore) CreateAuthority(ctx context.Context, item *domain.ClientAuthority, keyPEM string) error {
	encrypted, err := s.encrypt(keyPEM)
	if err != nil {
		return err
	}
	item.KeyEncrypted = encrypted
	return s.db.WithContext(ctx).Create(item).Error
}

func (s *ClientCertificateStore) AuthorityKey(item domain.ClientAuthority) (string, error) {
	return s.decrypt(item.KeyEncrypted)
}

// ReencryptKeys moves the keys of the authorities to the active secret.
func (s *ClientCertificateStore) ReencryptKeys(ctx context.Context) (int, error) {
	items, err := s.Authorities(ctx)
	if err != nil {
		return 0, err
	}
	updated := 0
	for _, item := range items {
		if item.KeyEncrypted == "" || len(s.secrets) == 0 {
			continue
		}
		if _, err := secureconfig.DecryptStringAuto(s.secrets[:1], item.KeyEncrypted); err == nil {
			continue
		}
		key, err := s.decrypt(item.KeyEncrypted)
		if err != nil {
			continue
		}
		encrypted, err := s.encrypt(key)
		if err != nil {
			return updated, err
		}
		if err := s.db.WithContext(ctx).Model(&item).Update("key_encrypted", encrypted).Error; err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

// DeleteAuthority also revokes what the authority signed.
func (s *ClientCertificateStore) DeleteAuthority(ctx context.Context, id uint, at time.Time) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := revokeClientCertificates(tx.Where("authority_id = ?", id), at).Error; err != nil {
			return err
		}
		return deleteRow(tx, &domain.ClientAuthority{}, id, "")
	})
}

func (s *ClientCertificateStore) List(ctx context.Context) ([]domain.ClientCertificate, error) {
	var items []domain.ClientCertificate
	err := s.db.WithContext(ctx).Omit("file_encrypted").Order("id desc").Find(&items).Error
	return items, err
}

func (s *ClientCertificateStore) Create(ctx context.Context, item *domain.ClientCertificate, file string) error {
	encrypted, err := s.encrypt(file)
	if err != nil {
		return err
	}
	item.FileEncrypted = encrypted
	return conflict(s.db.WithContext(ctx).Create(item).Error)
}

func (s *ClientCertificateStore) GetByID(ctx context.Context, id uint) (*domain.ClientCertificate, error) {
	return s.first(ctx, "id = ?", id)
}

// FindByIdentity does not know certificates whose authority was removed.
func (s *ClientCertificateStore) FindByIdentity(ctx context.Context, identity string) (*domain.ClientCertificate, error) {
	return s.first(ctx, "identity = ? AND authority_id IN (SELECT id FROM client_authorities)", identity)
}

func (s *ClientCertificateStore) first(ctx context.Context, query string, args ...any) (*domain.ClientCertificate, error) {
	var item domain.ClientCertificate
	err := s.db.WithContext(ctx).Omit("file_encrypted").Where(query, args...).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *ClientCertificateStore) Touch(ctx context.Context, id uint, at time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.ClientCertificate{}).Where("id = ?", id).Update("last_used_at", at.UTC()).Error
}

func (s *ClientCertificateStore) Revoke(ctx context.Context, id uint, at time.Time) error {
	result := revokeClientCertificates(s.db.WithContext(ctx).Where("id = ?", id), at)
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrNotFound
	}
	return result.Error
}

// RevokeOfUser is for people who are gone.
func (s *ClientCertificateStore) RevokeOfUser(ctx context.Context, userID uint, at time.Time) error {
	return revokeClientCertificates(s.db.WithContext(ctx).Where("user_id = ?", userID), at).Error
}

func revokeClientCertificates(db *gorm.DB, at time.Time) *gorm.DB {
	return db.Model(&domain.ClientCertificate{}).Where("revoked_at IS NULL").
		Updates(map[string]any{"revoked_at": at.UTC(), "file_encrypted": "", "file_token_hash": "", "file_until": nil})
}

// File returns the file a phone fetches with a token.
func (s *ClientCertificateStore) File(ctx context.Context, tokenHash string, at time.Time) (*domain.ClientCertificate, string, error) {
	var item domain.ClientCertificate
	err := s.db.WithContext(ctx).Where("file_token_hash = ? AND file_until > ? AND revoked_at IS NULL", tokenHash, at.UTC()).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || tokenHash == "" {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	file, err := s.decrypt(item.FileEncrypted)
	return &item, file, err
}

func (s *ClientCertificateStore) DropOldFiles(ctx context.Context, at time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.ClientCertificate{}).Where("file_until <= ?", at.UTC()).
		Updates(map[string]any{"file_encrypted": "", "file_token_hash": "", "file_until": nil}).Error
}
