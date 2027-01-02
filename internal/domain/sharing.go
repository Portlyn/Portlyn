package domain

import "time"

const (
	VisitMethodAccount = "account"
	VisitMethodLink    = "link"

	VisitMethodDevice      = "device"
	VisitMethodKey         = "key"
	VisitMethodCertificate = "certificate"
)

// SharedLink lets people without an account into one service.
type SharedLink struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	ServiceID uint   `gorm:"index;not null" json:"service_id"`
	Name      string `gorm:"size:255;not null" json:"name"`
	TokenHash string `gorm:"uniqueIndex;size:64;not null" json:"-"`
	// MaxUses is zero for a link without a limit.
	MaxUses    int        `gorm:"not null" json:"max_uses"`
	Uses       int        `gorm:"not null" json:"uses"`
	ExpiresAt  *time.Time `gorm:"index" json:"expires_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	EndedAt    *time.Time `gorm:"index" json:"-"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Visit is somebody who got into a service, from the first request until the
// access ends.
type Visit struct {
	ID        string `gorm:"primaryKey;size:64" json:"id"`
	ServiceID uint   `gorm:"index;not null" json:"service_id"`
	// Method is one of the VisitMethod or AccessMethod values.
	Method    string `gorm:"size:32;not null" json:"method"`
	LinkID    *uint  `gorm:"index" json:"link_id"`
	SessionID *uint  `gorm:"index" json:"-"`
	// Source is the device, key or certificate the visitor came with.
	SourceID       *uint      `json:"source_id"`
	SourceName     string     `gorm:"size:255;not null;default:''" json:"source_name"`
	UserID         *uint      `gorm:"index" json:"user_id"`
	Email          string     `gorm:"size:255;not null" json:"email"`
	PINFingerprint string     `gorm:"size:64;not null" json:"-"`
	RemoteAddr     string     `gorm:"size:255;not null" json:"remote_addr"`
	UserAgent      string     `gorm:"size:512;not null" json:"user_agent"`
	Country        string     `gorm:"size:2;not null" json:"country"`
	FirstSeenAt    time.Time  `gorm:"not null" json:"first_seen_at"`
	LastSeenAt     time.Time  `gorm:"not null" json:"last_seen_at"`
	ExpiresAt      time.Time  `gorm:"index;not null" json:"expires_at"`
	EndedAt        *time.Time `gorm:"index" json:"-"`
}

func (Visit) TableName() string { return "service_visits" }
