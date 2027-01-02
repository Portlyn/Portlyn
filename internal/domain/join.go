package domain

import (
	"net/netip"
	"time"
)

// JoinLink lets friends allow their own address on ports of a game server.
type JoinLink struct {
	ID             uint       `gorm:"primaryKey"`
	Name           string     `gorm:"size:255;not null"`
	TokenHash      string     `gorm:"size:64;not null;uniqueIndex"`
	TokenEncrypted string     `gorm:"type:text;not null"`
	ExpiresAt      *time.Time `gorm:"index"`
	// StartPagePortID is set for the link that people join without knowing it,
	// from their start page. It has no token.
	StartPagePortID *uint          `gorm:"uniqueIndex"`
	Ports           []JoinLinkPort `gorm:"foreignKey:JoinLinkID"`
	Guests          []JoinGuest    `gorm:"foreignKey:JoinLinkID"`
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (l JoinLink) Active(now time.Time) bool {
	return l.ExpiresAt == nil || now.Before(*l.ExpiresAt)
}

type JoinLinkPort struct {
	JoinLinkID    uint         `gorm:"primaryKey;autoIncrement:false"`
	JoinLink      *JoinLink    `gorm:"constraint:OnDelete:CASCADE"`
	PortForwardID uint         `gorm:"primaryKey;autoIncrement:false;index"`
	PortForward   *PortForward `gorm:"constraint:OnDelete:CASCADE"`
}

// JoinGuest is one browser that used a link. It has at most one address per
// protocol version, a new one takes the place of the old one.
type JoinGuest struct {
	ID         uint      `gorm:"primaryKey"`
	JoinLinkID uint      `gorm:"not null;index"`
	JoinLink   *JoinLink `gorm:"constraint:OnDelete:CASCADE"`
	Name       string    `gorm:"size:64;not null"`
	KeyHash    string    `gorm:"size:64;not null"`
	UserID     *uint     `gorm:"index"`
	IPv4       string    `gorm:"column:ipv4;size:64;not null"`
	IPv6       string    `gorm:"column:ipv6;size:64;not null"`
	Removed    bool      `gorm:"not null"`
	CreatedAt  time.Time
	SeenAt     time.Time `gorm:"not null"`
}

func (g *JoinGuest) SetAddress(addr netip.Addr) {
	network := GuestNetwork(addr).String()
	if addr.Unmap().Is4() {
		g.IPv4 = network
	} else {
		g.IPv6 = network
	}
}

func (g JoinGuest) Networks() []netip.Prefix {
	out := make([]netip.Prefix, 0, 2)
	for _, value := range []string{g.IPv4, g.IPv6} {
		if prefix, err := netip.ParsePrefix(value); err == nil {
			out = append(out, prefix)
		}
	}
	return out
}

func (g JoinGuest) Has(addr netip.Addr) bool {
	for _, network := range g.Networks() {
		if network.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

// GuestNetwork is what an address is allowed as. Machines change their IPv6
// address within the /64 of their network.
func GuestNetwork(addr netip.Addr) netip.Prefix {
	addr = addr.Unmap().WithZone("")
	bits := 32
	if !addr.Is4() {
		bits = 64
	}
	prefix, _ := addr.Prefix(bits)
	return prefix
}

// PortGrant lets a network use a port until a point in time, or for good.
type PortGrant struct {
	PortForwardID uint
	Network       netip.Prefix
	Until         *time.Time
}
