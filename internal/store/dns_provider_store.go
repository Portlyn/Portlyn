package store

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type DNSProviderStore struct {
	db *gorm.DB
}

func NewDNSProviderStore(db *gorm.DB) *DNSProviderStore {
	return &DNSProviderStore{db: db}
}

func (s *DNSProviderStore) List(ctx context.Context) ([]domain.DNSProvider, error) {
	var items []domain.DNSProvider
	err := s.db.WithContext(ctx).Order("name asc").Find(&items).Error
	return items, err
}

func (s *DNSProviderStore) Count(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.DNSProvider{}).Count(&count).Error
	return count, err
}

func (s *DNSProviderStore) Create(ctx context.Context, item *domain.DNSProvider) error {
	return conflict(s.db.WithContext(ctx).Create(item).Error)
}

func (s *DNSProviderStore) GetByID(ctx context.Context, id uint) (*domain.DNSProvider, error) {
	var item domain.DNSProvider
	err := s.db.WithContext(ctx).First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *DNSProviderStore) Update(ctx context.Context, item *domain.DNSProvider) error {
	return conflict(s.db.WithContext(ctx).Save(item).Error)
}

// SaveTest writes only what the sign-in at the provider showed.
func (s *DNSProviderStore) SaveTest(ctx context.Context, item *domain.DNSProvider) error {
	return s.db.WithContext(ctx).Model(&domain.DNSProvider{}).Where("id = ?", item.ID).UpdateColumns(map[string]any{
		"last_tested_at":   item.LastTestedAt,
		"last_test_status": item.LastTestStatus,
		"last_test_error":  item.LastTestError,
		"zones":            item.Zones,
	}).Error
}

func (s *DNSProviderStore) Delete(ctx context.Context, id uint) error {
	db := s.db.WithContext(ctx)
	if err := inUse(db, &domain.Certificate{}, "primary_domain", "dns_provider_id", id); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&domain.Domain{}).Where("dns_provider_id = ?", id).UpdateColumn("dns_provider_id", nil).Error; err != nil {
			return err
		}
		return deleteRow(tx, &domain.DNSProvider{}, id, "")
	})
}
