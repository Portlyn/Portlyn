package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var appShortcuts = Migration{
	ID: "0026_app_shortcuts",
	Up: func(db *gorm.DB) error {
		if db.Migrator().HasTable(&domain.AppShortcut{}) {
			return nil
		}
		return db.Migrator().CreateTable(&domain.AppShortcut{})
	},
	Down: func(db *gorm.DB) error {
		return db.Migrator().DropTable(&domain.AppShortcut{})
	},
}
