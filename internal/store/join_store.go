package store

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

const (
	MaxGuestsPerLink = 100
	// People behind one address, a flat share for example.
	maxGuestsPerAddress = 8
	maxNewGuests        = 30
	newGuestsWindow     = 10 * time.Minute
)

var (
	ErrJoinLinkFull = errors.New("too many people joined by this link")
	ErrGuestRemoved = errors.New("the owner removed this guest")
	ErrJoinLinkBusy = errors.New("too many people joined by this link just now")
)

type JoinStore struct {
	db *gorm.DB
}

func NewJoinStore(db *gorm.DB) *JoinStore {
	return &JoinStore{db: db}
}

func (s *JoinStore) query(ctx context.Context) *gorm.DB {
	return s.db.WithContext(ctx).
		Preload("Ports", func(db *gorm.DB) *gorm.DB { return db.Order("port_forward_id asc") }).
		Preload("Guests", func(db *gorm.DB) *gorm.DB { return db.Order("id asc") })
}

func (s *JoinStore) List(ctx context.Context) ([]domain.JoinLink, error) {
	var items []domain.JoinLink
	if err := s.query(ctx).Order("id desc").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, s.withoutFormerPeople(ctx, items)
}

func (s *JoinStore) GetByID(ctx context.Context, id uint) (*domain.JoinLink, error) {
	return s.first(ctx, "id = ?", id)
}

func (s *JoinStore) GetByTokenHash(ctx context.Context, hash string) (*domain.JoinLink, error) {
	return s.first(ctx, "token_hash = ?", hash)
}

func (s *JoinStore) first(ctx context.Context, where string, value any) (*domain.JoinLink, error) {
	var item domain.JoinLink
	if err := s.query(ctx).Where(where, value).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	items := []domain.JoinLink{item}
	err := s.withoutFormerPeople(ctx, items)
	return &items[0], err
}

// Create closes the ports to everybody else in the same step.
func (s *JoinStore) Create(ctx context.Context, item *domain.JoinLink, ports []uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Ports", "Guests").Create(item).Error; err != nil {
			return err
		}
		return setJoinPorts(tx, item.ID, ports)
	})
}

// Update changes name and end, and the ports unless they are nil. It does not
// use Save, that would bring back a link that was ended in the meantime.
func (s *JoinStore) Update(ctx context.Context, item *domain.JoinLink, ports []uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&domain.JoinLink{ID: item.ID}).Select("name", "expires_at").Updates(item)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrNotFound
		}
		if ports == nil {
			return nil
		}
		if err := tx.Where("join_link_id = ?", item.ID).Delete(&domain.JoinLinkPort{}).Error; err != nil {
			return err
		}
		return setJoinPorts(tx, item.ID, ports)
	})
}

func setJoinPorts(tx *gorm.DB, link uint, ports []uint) error {
	closed := tx.Model(&domain.PortForward{}).Where("id IN ?", ports).Update("join_required", true)
	if closed.Error != nil {
		return closed.Error
	}
	if int(closed.RowsAffected) != len(ports) {
		return ErrNotFound
	}
	for _, port := range ports {
		if err := tx.Create(&domain.JoinLinkPort{JoinLinkID: link, PortForwardID: port}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *JoinStore) Delete(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { return deleteJoinLink(tx, id) })
}

func deleteJoinLink(tx *gorm.DB, id uint) error {
	if _, err := lockJoinLink(tx, id); err != nil {
		return err
	}
	for _, child := range []any{&domain.JoinGuest{}, &domain.JoinLinkPort{}} {
		if err := tx.Where("join_link_id = ?", id).Delete(child).Error; err != nil {
			return err
		}
	}
	return tx.Delete(&domain.JoinLink{}, id).Error
}

// lockJoinLink comes before every other change of a link and its guests, so
// that they wait for each other. SQLite has a single connection anyway.
func lockJoinLink(tx *gorm.DB, id uint) (domain.JoinLink, error) {
	var link domain.JoinLink
	err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).First(&link, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	return link, err
}

// Join adds a guest or moves a known one to a new address. The key hash names
// the browser. Whoever was removed stays out with that browser and address.
// The address may be missing when the hub cannot see it.
func (s *JoinStore) Join(ctx context.Context, link uint, keyHash, name string, addr netip.Addr) (*domain.JoinGuest, error) {
	return s.join(ctx, link, domain.JoinGuest{KeyHash: keyHash, Name: name}, addr)
}

func (s *JoinStore) join(ctx context.Context, link uint, who domain.JoinGuest, addr netip.Addr) (*domain.JoinGuest, error) {
	keyHash, name := who.KeyHash, who.Name
	var guest domain.JoinGuest
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockJoinLink(tx, link)
		if err != nil {
			return err
		}
		if !current.Active(time.Now()) {
			return ErrNotFound
		}
		var guests []domain.JoinGuest
		if err := tx.Where("join_link_id = ?", link).Order("id asc").Find(&guests).Error; err != nil {
			return err
		}
		sameAddress, fresh := 0, 0
		for _, item := range guests {
			if item.KeyHash == keyHash {
				guest = item
			} else if item.Has(addr) {
				sameAddress++
			}
			if time.Since(item.CreatedAt) < newGuestsWindow {
				fresh++
			}
			if item.Removed && (item.KeyHash == keyHash || item.Has(addr)) {
				return ErrGuestRemoved
			}
		}
		if guest.ID == 0 && (len(guests) >= MaxGuestsPerLink || sameAddress >= maxGuestsPerAddress) {
			return ErrJoinLinkFull
		}
		if guest.ID == 0 && fresh >= maxNewGuests {
			return ErrJoinLinkBusy
		}
		guest.JoinLinkID, guest.KeyHash = link, keyHash
		if name != "" {
			guest.Name = name
		}
		if addr.IsValid() {
			guest.SetAddress(addr)
		}
		guest.SeenAt = time.Now().UTC()
		if guest.ID == 0 {
			guest.UserID = who.UserID
			return tx.Omit("JoinLink").Create(&guest).Error
		}
		// Without the removed flag, the owner may set it right now.
		return tx.Model(&guest).Select("name", "ipv4", "ipv6", "seen_at").Updates(&guest).Error
	})
	if err != nil {
		return nil, err
	}
	return &guest, nil
}

// AddAddress gives a guest of an active link a second address.
func (s *JoinStore) AddAddress(ctx context.Context, link, guest uint, addr netip.Addr) error {
	item, err := s.GetByID(ctx, link)
	if err != nil {
		return err
	}
	for _, known := range item.Guests {
		if known.ID == guest {
			_, err := s.Join(ctx, link, known.KeyHash, "", addr)
			return err
		}
	}
	return ErrNotFound
}

func (s *JoinStore) SetGuestRemoved(ctx context.Context, link, guest uint, removed bool) error {
	result := s.db.WithContext(ctx).Model(&domain.JoinGuest{}).
		Where("id = ? AND join_link_id = ?", guest, link).Update("removed", removed)
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrNotFound
	}
	return result.Error
}

// Grants lists who may use which port because of a link.
func (s *JoinStore) Grants(ctx context.Context) ([]domain.PortGrant, error) {
	links, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.PortGrant
	for _, link := range links {
		if !link.Active(time.Now()) {
			continue
		}
		for _, guest := range link.Guests {
			if guest.Removed {
				continue
			}
			for _, network := range guest.Networks() {
				for _, port := range link.Ports {
					out = append(out, domain.PortGrant{PortForwardID: port.PortForwardID, Network: network, Until: link.ExpiresAt})
				}
			}
		}
	}
	return out, nil
}
