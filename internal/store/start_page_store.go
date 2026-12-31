package store

import (
	"context"
	"errors"
	"net/netip"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

// StartPageLink returns the link that people on the start page of a port join.
// The first one creates it. The caller passes only ports that are closed to
// others already.
func (s *JoinStore) StartPageLink(ctx context.Context, port domain.PortForward, ports []uint, tokenHash string) (*domain.JoinLink, error) {
	var link domain.JoinLink
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		created := domain.JoinLink{Name: port.Name, TokenHash: tokenHash, StartPagePortID: &port.ID}
		if err := tx.Omit("Ports", "Guests").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "start_page_port_id"}}, DoNothing: true}).Create(&created).Error; err != nil {
			return err
		}
		if err := tx.Where("start_page_port_id = ?", port.ID).First(&link).Error; err != nil {
			return err
		}
		if _, err := lockJoinLink(tx, link.ID); err != nil {
			return err
		}
		if err := tx.Where("join_link_id = ? AND port_forward_id NOT IN ?", link.ID, ports).Delete(&domain.JoinLinkPort{}).Error; err != nil {
			return err
		}
		for _, id := range ports {
			row := domain.JoinLinkPort{JoinLinkID: link.ID, PortForwardID: id}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return s.GetByID(ctx, link.ID)
}

// JoinAccount is Join for somebody who is signed in.
func (s *JoinStore) JoinAccount(ctx context.Context, link, user uint, name string, addr netip.Addr) (*domain.JoinGuest, error) {
	return s.join(ctx, link, domain.JoinGuest{KeyHash: domain.AccountGuestKey(user), Name: name, UserID: &user}, addr)
}

// withoutFormerPeople leaves out guests who do not find the port on their
// start page any more. That ends their access, also after they left a group or
// their account was turned off.
func (s *JoinStore) withoutFormerPeople(ctx context.Context, links []domain.JoinLink) error {
	var portIDs, userIDs []uint
	for _, link := range links {
		if link.StartPagePortID != nil {
			portIDs = append(portIDs, *link.StartPagePortID)
		}
		for _, guest := range link.Guests {
			if guest.UserID != nil {
				userIDs = append(userIDs, *guest.UserID)
			}
		}
	}
	if len(userIDs) == 0 {
		return nil
	}
	db := s.db.WithContext(ctx)
	var (
		ports   []domain.PortForward
		users   []domain.User
		members []domain.GroupMembership
	)
	if err := errors.Join(
		db.Where("id IN ?", portIDs).Find(&ports).Error,
		db.Where("id IN ?", userIDs).Find(&users).Error,
		db.Where("user_id IN ?", userIDs).Find(&members).Error,
	); err != nil {
		return err
	}
	people := make(map[uint]*domain.User, len(users))
	for i := range users {
		people[users[i].ID] = &users[i]
	}
	groups := make(map[uint][]uint, len(users))
	for _, member := range members {
		groups[member.UserID] = append(groups[member.UserID], member.GroupID)
	}
	shown := make(map[uint]domain.StartPage, len(ports))
	for _, port := range ports {
		shown[port.ID] = port.StartPage
	}
	for i, link := range links {
		links[i].Guests = slices.DeleteFunc(link.Guests, func(guest domain.JoinGuest) bool {
			return guest.UserID != nil && (link.StartPagePortID == nil || !shown[*link.StartPagePortID].ShownTo(people[*guest.UserID], groups[*guest.UserID]))
		})
	}
	return nil
}

// forgetOnStartPages removes a user from the ports that name single people.
func forgetOnStartPages(tx *gorm.DB, userID uint) error {
	var ports []domain.PortForward
	if err := tx.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("start_page_users <> '[]'").Find(&ports).Error; err != nil {
		return err
	}
	for _, port := range ports {
		if !slices.Contains(port.StartPageUsers, userID) {
			continue
		}
		left := slices.DeleteFunc(port.StartPageUsers, func(id uint) bool { return id == userID })
		if err := tx.Model(&domain.PortForward{ID: port.ID}).Update("start_page_users", left).Error; err != nil {
			return err
		}
	}
	return nil
}

func deleteStartPageLink(tx *gorm.DB, port uint) error {
	var link domain.JoinLink
	err := tx.Where("start_page_port_id = ?", port).First(&link).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return deleteJoinLink(tx, link.ID)
}
