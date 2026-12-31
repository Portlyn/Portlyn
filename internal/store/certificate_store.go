package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type CertificateStore struct {
	db *gorm.DB
}

func NewCertificateStore(db *gorm.DB) *CertificateStore {
	return &CertificateStore{db: db}
}

func (s *CertificateStore) List(ctx context.Context) ([]domain.Certificate, error) {
	var items []domain.Certificate
	err := s.db.WithContext(ctx).
		Preload("Domain").
		Preload("SANs").
		Preload("DNSProvider").
		Order("id asc").
		Find(&items).Error
	return items, err
}

func (s *CertificateStore) ListByDomainID(ctx context.Context, domainID uint) ([]domain.Certificate, error) {
	var items []domain.Certificate
	err := s.db.WithContext(ctx).Preload("Domain").Preload("SANs").Where("domain_id = ?", domainID).Order("id asc").Find(&items).Error
	return items, err
}

func (s *CertificateStore) Create(ctx context.Context, item *domain.Certificate) error {
	return s.db.WithContext(ctx).Create(item).Error
}

func (s *CertificateStore) Count(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.Certificate{}).Count(&count).Error
	return count, err
}

func (s *CertificateStore) GetByID(ctx context.Context, id uint) (*domain.Certificate, error) {
	var item domain.Certificate
	err := s.db.WithContext(ctx).
		Preload("Domain").
		Preload("SANs").
		Preload("DNSProvider").
		First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *CertificateStore) Update(ctx context.Context, item *domain.Certificate) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.WithContext(ctx).Omit("Domain", "DNSProvider", "SANs").Save(item).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Where("certificate_id = ?", item.ID).Delete(&domain.CertificateSAN{}).Error; err != nil {
			return err
		}
		if len(item.SANs) == 0 {
			return nil
		}
		for i := range item.SANs {
			item.SANs[i].ID = 0
			item.SANs[i].CertificateID = item.ID
		}
		return tx.WithContext(ctx).Create(&item.SANs).Error
	})
}

func (s *CertificateStore) Delete(ctx context.Context, id uint) error {
	result := s.db.WithContext(ctx).Delete(&domain.Certificate{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SaveResult writes what an attempt brought and leaves alone what an admin may
// have changed in the meantime.
func (s *CertificateStore) SaveResult(ctx context.Context, item *domain.Certificate) error {
	return s.db.WithContext(ctx).
		Model(&domain.Certificate{}).
		Where("id = ?", item.ID).
		UpdateColumns(map[string]any{
			"status":          item.Status,
			"step":            item.Step,
			"last_error":      item.LastError,
			"failure_code":    item.FailureCode,
			"failure_count":   item.FailureCount,
			"next_attempt_at": item.NextAttemptAt,
			"issued_at":       item.IssuedAt,
			"expires_at":      item.ExpiresAt,
			"last_checked_at": item.LastCheckedAt,
			"next_renewal_at": item.NextRenewalAt,
		}).Error
}

func (s *CertificateStore) SetStep(ctx context.Context, id uint, step string) error {
	return s.db.WithContext(ctx).
		Model(&domain.Certificate{}).
		Where("id = ?", id).
		UpdateColumn("step", step).Error
}

// SetStatus asks for another attempt, right away and without the past failures.
func (s *CertificateStore) SetStatus(ctx context.Context, id uint, status string) error {
	return s.db.WithContext(ctx).
		Model(&domain.Certificate{}).
		Where("id = ?", id).
		UpdateColumns(map[string]any{"status": status, "failure_count": 0, "next_attempt_at": nil}).Error
}

// ListDue returns what needs an attempt now: requested certificates, failed ones
// and those that expire before the given time.
func (s *CertificateStore) ListDue(ctx context.Context, now, expiresBefore time.Time) ([]domain.Certificate, error) {
	var items []domain.Certificate
	err := s.db.WithContext(ctx).
		Preload("Domain").
		Preload("SANs").
		Preload("DNSProvider").
		Where("imported = ?", false).
		Where("next_attempt_at IS NULL OR next_attempt_at <= ?", now).
		Where("status IN ? OR (is_auto_renew = ? AND (status = ? OR expires_at <= ?))",
			[]string{domain.CertificateStatusPending, domain.CertificateStatusRenewing}, true, domain.CertificateStatusFailed, expiresBefore).
		Order("expires_at asc, id asc").
		Find(&items).Error
	return items, err
}

// ImportedNames returns every name that has an imported certificate.
func (s *CertificateStore) ImportedNames(ctx context.Context) (map[string]bool, error) {
	var items []domain.Certificate
	if err := s.db.WithContext(ctx).Preload("SANs").Where("imported = ?", true).Find(&items).Error; err != nil {
		return nil, err
	}
	names := make(map[string]bool, len(items))
	for _, item := range items {
		names[strings.ToLower(item.PrimaryDomain)] = true
		for _, san := range item.SANs {
			names[strings.ToLower(san.DomainName)] = true
		}
	}
	return names, nil
}
