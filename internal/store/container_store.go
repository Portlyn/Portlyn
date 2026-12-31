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

// SetLink replaces the link a service may already have. A pause because of the
// container before ends with the new one.
func (s *ContainerStore) SetLink(ctx context.Context, link *domain.ServiceContainer) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var before []domain.ServiceContainer
		if err := tx.Where("service_id = ?", link.ServiceID).Limit(1).Find(&before).Error; err != nil {
			return err
		}
		link.Paused = len(before) > 0 && before[0].Paused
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
		if columns["enabled"] == true {
			ended := tx.Model(&domain.ServiceContainer{}).Where("id = ? AND paused = ?", link.ID, true).UpdateColumn("paused", false)
			if ended.Error != nil {
				return ended.Error
			}
			if ended.RowsAffected == 0 {
				// Meanwhile somebody paused the service by hand.
				delete(columns, "enabled")
			}
		}
		if len(columns) > 0 {
			if err := tx.Model(&domain.Service{}).Where("id = ?", link.ServiceID).Updates(columns).Error; err != nil {
				return err
			}
		}
		if err := moveFirstTarget(tx, link.ServiceID, columns); err != nil {
			return err
		}
		if _, decided := columns["enabled"]; link.Paused && !decided {
			tx = tx.Omit("Paused")
		}
		return tx.Save(link).Error
	})
}

// moveFirstTarget keeps what belongs to the machine, the container is still on it.
func moveFirstTarget(tx *gorm.DB, serviceID uint, columns map[string]any) error {
	changes := map[string]any{}
	if address, ok := columns["target_url"]; ok {
		changes["url"] = address
	}
	if node, ok := columns["node_id"]; ok {
		changes["node_id"], changes["mac"] = node, ""
	}
	if len(changes) == 0 {
		return nil
	}
	return tx.Model(&domain.ServiceTarget{}).Where("service_id = ? AND position = 0", serviceID).Updates(changes).Error
}

// ForgetPause leaves it to people whether the service is paused. Its container
// does not end a pause that somebody wants.
func (s *ContainerStore) ForgetPause(ctx context.Context, serviceID uint) error {
	return s.db.WithContext(ctx).Model(&domain.ServiceContainer{}).Where("service_id = ?", serviceID).UpdateColumn("paused", false).Error
}

func (s *ContainerStore) Seen(ctx context.Context, id uint, at time.Time) error {
	return s.db.WithContext(ctx).Model(&domain.ServiceContainer{}).Where("id = ?", id).UpdateColumn("seen_at", at).Error
}
