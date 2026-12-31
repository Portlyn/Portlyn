package store

import (
	"gorm.io/gorm"
)

var changesOfHubs = Migration{
	ID:   "0033_changes",
	Up:   func(db *gorm.DB) error { return db.AutoMigrate(&change{}) },
	Down: func(db *gorm.DB) error { return db.Migrator().DropTable(&change{}) },
}
