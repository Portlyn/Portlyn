package domain

import "time"

// AppShortcut is what somebody did with an app on their start page.
type AppShortcut struct {
	UserID    uint       `gorm:"primaryKey;autoIncrement:false"`
	ServiceID uint       `gorm:"primaryKey;autoIncrement:false;index"`
	Pinned    bool       `gorm:"not null"`
	OpenedAt  *time.Time `gorm:"index"`
	User      *User      `gorm:"constraint:OnDelete:CASCADE"`
	Service   *Service   `gorm:"constraint:OnDelete:CASCADE"`
}
