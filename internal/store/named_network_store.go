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
)

// nodeAddressRefresh spares a write per heartbeat while nothing changes.
const nodeAddressRefresh = time.Minute

type NamedNetworkStore struct {
	db *gorm.DB
}

func NewNamedNetworkStore(db *gorm.DB) *NamedNetworkStore {
	return &NamedNetworkStore{db: db}
}

func (s *NamedNetworkStore) List(ctx context.Context) ([]domain.NamedNetwork, error) {
	var items []domain.NamedNetwork
	err := s.db.WithContext(ctx).Order("name asc").Find(&items).Error
	return items, err
}

func (s *NamedNetworkStore) GetByID(ctx context.Context, id uint) (*domain.NamedNetwork, error) {
	var item domain.NamedNetwork
	err := s.db.WithContext(ctx).First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *NamedNetworkStore) Create(ctx context.Context, item *domain.NamedNetwork) error {
	return s.db.WithContext(ctx).Create(item).Error
}

func (s *NamedNetworkStore) Update(ctx context.Context, item *domain.NamedNetwork) error {
	return s.db.WithContext(ctx).Save(item).Error
}

func (s *NamedNetworkStore) Delete(ctx context.Context, id uint) error {
	used, err := s.UsedBy(ctx, id)
	if err != nil {
		return err
	}
	if len(used) > 0 {
		return fmt.Errorf("%w by %s", ErrInUse, strings.Join(used, ", "))
	}
	return deleteRow(s.db.WithContext(ctx), &domain.NamedNetwork{}, id, "")
}

// UsedBy names everything whose lists refer to the network.
func (s *NamedNetworkStore) UsedBy(ctx context.Context, id uint) ([]string, error) {
	pattern := fmt.Sprintf(`%%network:%d"%%`, id)
	var used []string
	for _, place := range []struct {
		model any
		where string
	}{
		{&domain.Service{}, "ip_allowlist LIKE @ref OR ip_blocklist LIKE @ref OR access_rules LIKE @ref OR delivery LIKE @ref"},
		{&domain.PortForward{}, "ip_allowlist LIKE @ref OR ip_blocklist LIKE @ref"},
		{&domain.Domain{}, "ip_allowlist LIKE @ref OR ip_blocklist LIKE @ref"},
		{&domain.ServiceGroup{}, "access_rules LIKE @ref"},
	} {
		var names []string
		if err := s.db.WithContext(ctx).Model(place.model).Where(place.where, map[string]any{"ref": pattern}).Order("name").Pluck("name", &names).Error; err != nil {
			return nil, err
		}
		used = append(used, names...)
	}
	return slices.Compact(used), nil
}

func (s *NamedNetworkStore) NodeAddresses(ctx context.Context) ([]domain.NodeAddress, error) {
	var items []domain.NodeAddress
	err := s.db.WithContext(ctx).Order("node_id, family, source").Find(&items).Error
	return items, err
}

func (s *NamedNetworkStore) SaveNodeAddress(ctx context.Context, item domain.NodeAddress) error {
	db := s.db.WithContext(ctx)
	var known domain.NodeAddress
	if err := db.Where("node_id = ? AND source = ? AND family = ?", item.NodeID, item.Source, item.Family).Limit(1).Find(&known).Error; err != nil {
		return err
	}
	if known.Address == item.Address && known.Shared == item.Shared && item.SeenAt.Sub(known.SeenAt) < nodeAddressRefresh {
		return nil
	}
	return db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&item).Error
}

// DeviceAddresses are the tunnel addresses of all devices that may connect.
func (s *NamedNetworkStore) DeviceAddresses(ctx context.Context) ([]string, error) {
	var out []string
	err := s.db.WithContext(ctx).Model(&domain.Client{}).Where("enabled = ? AND wg_tunnel_ip <> ''", true).Pluck("wg_tunnel_ip", &out).Error
	return out, err
}
