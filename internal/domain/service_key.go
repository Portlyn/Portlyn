package domain

import "time"

// ServiceKey lets an app or a script into one service without a sign-in.
type ServiceKey struct {
	ID        uint            `gorm:"primaryKey" json:"id"`
	ServiceID uint            `gorm:"not null;index" json:"service_id"`
	Name      string          `gorm:"size:255;not null" json:"name"`
	Prefix    string          `gorm:"size:64;not null;uniqueIndex" json:"prefix"`
	KeyHash   string          `gorm:"size:128;not null" json:"-"`
	Paths     JSONStringSlice `gorm:"type:text;not null" json:"paths"`
	Methods   JSONStringSlice `gorm:"type:text;not null" json:"methods"`
	// InAddress allows the key as a query parameter, where it ends up in logs and
	// histories.
	InAddress   bool       `gorm:"not null" json:"in_address"`
	CreatedByID *uint      `json:"created_by_id"`
	LastUsedAt  *time.Time `json:"last_used_at"`
	ExpiresAt   *time.Time `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func (k ServiceKey) Expired(now time.Time) bool {
	return k.ExpiresAt != nil && !k.ExpiresAt.After(now)
}
