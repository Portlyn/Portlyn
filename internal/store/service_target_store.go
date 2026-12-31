package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func loadTargets(db *gorm.DB, services []domain.Service) error {
	if len(services) == 0 {
		return nil
	}
	query := db.Preload("Node").Order("service_id asc, position asc, id asc")
	if len(services) <= 100 {
		ids := make([]uint, 0, len(services))
		for _, service := range services {
			ids = append(ids, service.ID)
		}
		query = query.Where("service_id IN ?", ids)
	}
	var targets []domain.ServiceTarget
	if err := query.Find(&targets).Error; err != nil {
		return err
	}
	byService := make(map[uint][]domain.ServiceTarget, len(targets))
	for _, target := range targets {
		byService[target.ServiceID] = append(byService[target.ServiceID], target)
	}
	for i := range services {
		services[i].Targets = byService[services[i].ID]
	}
	return nil
}

func loadTargetsOf(db *gorm.DB, service *domain.Service) error {
	return db.Preload("Node").Where("service_id = ?", service.ID).Order("position asc, id asc").Find(&service.Targets).Error
}

// UpdateWithTargets saves the service and makes its list of targets the only
// one. Like Update it leaves out who is let in directly.
func (s *ServiceStore) UpdateWithTargets(ctx context.Context, item *domain.Service) error {
	return s.updateWithTargets(ctx, item, "Domain", "ServiceGroups.*", "Node", "AllowedUsers")
}

func (s *ServiceStore) UpdateWithTargetsAndPeople(ctx context.Context, item *domain.Service) error {
	return s.updateWithTargets(ctx, item, "Domain", "ServiceGroups.*", "Node")
}

func (s *ServiceStore) updateWithTargets(ctx context.Context, item *domain.Service, omit ...string) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(omit...).Save(item).Error; err != nil {
			return err
		}
		return saveTargets(tx, item)
	})
}

// saveTargets keeps the rows of targets that stay, they hold the port on the node.
func saveTargets(tx *gorm.DB, item *domain.Service) error {
	var known []uint
	if err := tx.Model(&domain.ServiceTarget{}).Where("service_id = ?", item.ID).Pluck("id", &known).Error; err != nil {
		return err
	}
	kept := make([]uint, 0, len(item.Targets))
	for i := range item.Targets {
		target := &item.Targets[i]
		target.ServiceID, target.Position = item.ID, i
		if !slices.Contains(known, target.ID) {
			target.ID = 0
		}
		if target.ID == 0 {
			if err := tx.Omit("Node").Create(target).Error; err != nil {
				return err
			}
		} else if err := tx.Model(target).Select("position", "url", "node_id", "mac").Updates(target).Error; err != nil {
			return err
		}
		kept = append(kept, target.ID)
	}
	gone := slices.DeleteFunc(known, func(id uint) bool { return slices.Contains(kept, id) })
	if len(gone) == 0 {
		return nil
	}
	return tx.Delete(&domain.ServiceTarget{}, gone).Error
}

// ClaimWake is true for one caller per pause, on all hubs together.
func (s *ServiceStore) ClaimWake(ctx context.Context, targetID uint, now time.Time, pause time.Duration) (bool, error) {
	result := s.db.WithContext(ctx).Model(&domain.ServiceTarget{}).
		Where("id = ? AND (woken_at IS NULL OR woken_at <= ?)", targetID, now.Add(-pause)).
		UpdateColumns(map[string]any{"woken_at": now, "wake_missed": false})
	return result.RowsAffected > 0, result.Error
}

func targetsInUse(db *gorm.DB, nodeID uint) error {
	var names []string
	services := db.Model(&domain.ServiceTarget{}).Select("service_id").Where("node_id = ?", nodeID)
	if err := db.Model(&domain.Service{}).Where("id IN (?)", services).Order("name").Pluck("name", &names).Error; err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	return fmt.Errorf("%w by %s", ErrInUse, strings.Join(names, ", "))
}

// TargetStates is what the last checks found out about single targets.
func (s *MonitorStore) TargetStates(ctx context.Context) ([]domain.MonitorState, error) {
	var states []domain.MonitorState
	err := s.db.WithContext(ctx).Where("kind = ?", domain.MonitorKindTarget).Find(&states).Error
	return states, err
}

// MissedWake is for packets that did not get to the network of the machine.
func (s *ServiceStore) MissedWake(ctx context.Context, targetID uint) error {
	return s.db.WithContext(ctx).Model(&domain.ServiceTarget{}).Where("id = ?", targetID).UpdateColumn("wake_missed", true).Error
}

// ForgetWake lets the next one try right away, because no packet went out.
func (s *ServiceStore) ForgetWake(ctx context.Context, targetID uint) error {
	return s.db.WithContext(ctx).Model(&domain.ServiceTarget{}).Where("id = ?", targetID).UpdateColumn("woken_at", nil).Error
}
