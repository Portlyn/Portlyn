package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var serviceDeliveryMigration = Migration{
	ID: "0020_service_delivery",
	Up: func(db *gorm.DB) error {
		if !db.Migrator().HasColumn(&domain.Service{}, "delivery") {
			if err := db.Migrator().AddColumn(&domain.Service{}, "Delivery"); err != nil {
				return err
			}
		}
		if db.Migrator().HasColumn(&domain.Domain{}, "www_redirect") {
			return nil
		}
		return db.Migrator().AddColumn(&domain.Domain{}, "WWWRedirect")
	},
	Down: func(db *gorm.DB) error {
		if err := db.Migrator().DropColumn(&domain.Domain{}, "WWWRedirect"); err != nil {
			return err
		}
		return db.Migrator().DropColumn(&domain.Service{}, "Delivery")
	},
}
