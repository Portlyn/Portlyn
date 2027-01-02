package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var serviceTargetFields = []string{"SpreadTargets", "HealthPath", "HealthStatus", "HealthInterval"}

var migration0019 = Migration{
	ID: "0019_service_targets",
	Up: func(db *gorm.DB) error {
		for _, field := range serviceTargetFields {
			if db.Migrator().HasColumn(&domain.Service{}, field) {
				continue
			}
			if err := db.Migrator().AddColumn(&domain.Service{}, field); err != nil {
				return err
			}
		}
		if db.Migrator().HasTable(&domain.ServiceTarget{}) {
			return nil
		}
		return db.Migrator().CreateTable(&domain.ServiceTarget{})
	},
	Down: func(db *gorm.DB) error {
		for _, field := range serviceTargetFields {
			if err := db.Migrator().DropColumn(&domain.Service{}, field); err != nil {
				return err
			}
		}
		return db.Migrator().DropTable(&domain.ServiceTarget{})
	},
}
