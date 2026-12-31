package domain

import "time"

// Lockdown has a single row. It stays out of AppSettings, because saving any
// setting writes that whole row and could end a lockdown by accident.
type Lockdown struct {
	ID        uint      `gorm:"primaryKey" json:"-"`
	Active    bool      `gorm:"not null" json:"active"`
	ChangedBy string    `gorm:"size:255;not null" json:"changed_by"`
	ChangedAt time.Time `gorm:"not null" json:"changed_at"`
}
