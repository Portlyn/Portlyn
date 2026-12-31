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

type ContainerStore struct {
	db *gorm.DB
}

func NewContainerStore(db *gorm.DB) *ContainerStore {
	return &ContainerStore{db: db}
}

func (s *ContainerStore) Hosts(ctx context.Context) ([]domain.ContainerHost, error) {
	var items []domain.ContainerHost
	err := s.db.WithContext(ctx).Order("node_id asc").Find(&items).Error
	return items, err
}

func (s *ContainerStore) LabelsAllowed(ctx context.Context, nodeID uint) (bool, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.ContainerHost{}).Where("node_id = ? AND labels_allowed = ?", nodeID, true).Count(&count).Error
	return count > 0, err
}

func (s *ContainerStore) AllowLabels(ctx context.Context, nodeID uint, allowed bool) error {
	return s.updateHost(ctx, nodeID, func(host *domain.ContainerHost) { host.LabelsAllowed = allowed })
}

func (s *ContainerStore) Hide(ctx context.Context, nodeID uint, name string, hidden bool) error {
	return s.updateHost(ctx, nodeID, func(host *domain.ContainerHost) {
		host.Hidden = slices.DeleteFunc(host.Hidden, func(item string) bool { return item == name })
		if hidden {
			host.Hidden = append(host.Hidden, name)
		}
	})
}

func (s *ContainerStore) updateHost(ctx context.Context, nodeID uint, change func(*domain.ContainerHost)) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fresh := domain.ContainerHost{NodeID: nodeID}
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "node_id"}}, DoNothing: true}).Create(&fresh).Error; err != nil {
			return err
		}
		var host domain.ContainerHost
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("node_id = ?", nodeID).First(&host).Error; err != nil {
			return err
		}
		change(&host)
		return tx.Save(&host).Error
	})
}

func (s *ContainerStore) Links(ctx context.Context) ([]domain.ServiceContainer, error) {
	var items []domain.ServiceContainer
	err := s.db.WithContext(ctx).Order("id asc").Find(&items).Error
	return items, err
}

func (s *ContainerStore) LinksOn(ctx context.Context, nodeID uint) ([]domain.ServiceContainer, error) {
	var items []domain.ServiceContainer
	err := s.db.WithContext(ctx).Where("node_id = ?", nodeID).Order("id asc").Find(&items).Error
	return items, err
}

func (s *ContainerStore) LinkOf(ctx context.Context, serviceID uint) (*domain.ServiceContainer, error) {
	var item domain.ServiceContainer
	err := s.db.WithContext(ctx).Where("service_id = ?", serviceID).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &item, err
}

// SetLink replaces the link a service may already have.
func (s *ContainerStore) SetLink(ctx context.Context, link *domain.ServiceContainer) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("service_id = ?", link.ServiceID).Delete(&domain.ServiceContainer{}).Error; err != nil {
			return err
		}
		return tx.Create(link).Error
	})
}

func (s *ContainerStore) Unlink(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Delete(&domain.ServiceContainer{}, id).Error
}

func (s *ContainerStore) CreateService(ctx context.Context, service *domain.Service, link *domain.ServiceContainer) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(service).Error; err != nil {
			return err
		}
		link.ServiceID = service.ID
		return tx.Create(link).Error
	})
}

// UpdateService changes the given columns of the service only, so it does not
// undo what an admin saves at the same moment.
func (s *ContainerStore) UpdateService(ctx context.Context, link *domain.ServiceContainer, columns map[string]any) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(columns) > 0 {
			if err := tx.Model(&domain.Service{}).Where("id = ?", link.ServiceID).Updates(columns).Error; err != nil {
				return err
			}
		}
		return tx.Save(link).Error
	})
}

func (s *ContainerStore) Seen(ctx context.Context, id uint, at time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.ServiceContainer{}).Where("id = ?", id).UpdateColumn("seen_at", at).Error
}
