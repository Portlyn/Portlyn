package store

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type ServiceStore struct {
	db *gorm.DB
}

func NewServiceStore(db *gorm.DB) *ServiceStore {
	return &ServiceStore{db: db}
}

func (s *ServiceStore) List(ctx context.Context) ([]domain.Service, error) {
	var items []domain.Service
	err := s.db.WithContext(ctx).Preload("Domain").Preload("ServiceGroups").Preload("Node").Order("id asc").Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, loadTargets(s.db.WithContext(ctx), items)
}

func (s *ServiceStore) Create(ctx context.Context, item *domain.Service) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		return saveTargets(tx, item)
	})
}

func (s *ServiceStore) Count(ctx context.Context) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.Service{}).Count(&count).Error
	return count, err
}

func (s *ServiceStore) GetByID(ctx context.Context, id uint) (*domain.Service, error) {
	var item domain.Service
	err := s.db.WithContext(ctx).Preload("Domain").Preload("ServiceGroups").Preload("Node").First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, loadTargetsOf(s.db.WithContext(ctx), &item)
}

// Update leaves out who is let in directly. That list also changes on its own,
// and saving an older copy would let somebody in again.
func (s *ServiceStore) Update(ctx context.Context, item *domain.Service) error {
	return s.db.WithContext(ctx).Omit("Domain", "ServiceGroups.*", "Node", "AllowedUsers").Save(item).Error
}

func (s *ServiceStore) Delete(ctx context.Context, id uint) error {
	return deleteRow(s.db.WithContext(ctx), &domain.Service{}, id, "service_id",
		&domain.ServiceGroupMembership{}, &domain.ServiceExposureReport{}, &domain.ServiceTarget{}, &domain.ServiceContainer{},
		&domain.ServiceHostKey{}, &domain.SharedLink{}, &domain.Visit{}, &domain.ServiceKey{}, &domain.AccessRequest{})
}

// ReplaceServiceGroups fails for a group that does not exist. Without Omit gorm
// creates it, with nothing but its number.
func (s *ServiceStore) ReplaceServiceGroups(ctx context.Context, serviceID uint, groupIDs []uint) error {
	service := &domain.Service{ID: serviceID}
	groups := make([]domain.ServiceGroup, 0, len(groupIDs))
	for _, id := range groupIDs {
		groups = append(groups, domain.ServiceGroup{ID: id})
	}
	return s.db.WithContext(ctx).Model(service).Omit("ServiceGroups.*").Association("ServiceGroups").Replace(groups)
}

func (s *ServiceStore) FindByRoute(ctx context.Context, domainID uint, subdomain, path string) (*domain.Service, error) {
	var item domain.Service
	err := s.db.WithContext(ctx).
		Preload("Domain").
		Preload("ServiceGroups").
		Preload("Node").
		Where("domain_id = ? AND subdomain = ? AND path = ?", domainID, subdomain, path).
		First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, loadTargetsOf(s.db.WithContext(ctx), &item)
}

func (s *ServiceStore) ListByDomainID(ctx context.Context, domainID uint) ([]domain.Service, error) {
	var items []domain.Service
	err := s.db.WithContext(ctx).
		Preload("Domain").
		Preload("ServiceGroups").
		Preload("Node").
		Where("domain_id = ?", domainID).
		Order("id asc").
		Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, loadTargets(s.db.WithContext(ctx), items)
}
