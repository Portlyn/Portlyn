package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var serviceKeysMigration = Migration{
	ID: "0017_service_keys",
	Up: func(db *gorm.DB) error {
		if db.Migrator().HasTable(&domain.ServiceKey{}) {
			return nil
		}
		return db.Migrator().CreateTable(&domain.ServiceKey{})
	},
	Down: func(db *gorm.DB) error {
		return db.Migrator().DropTable(&domain.ServiceKey{})
	},
}
