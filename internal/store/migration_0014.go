package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var containersMigration = Migration{
	ID: "0014_containers",
	Up: func(db *gorm.DB) error {
		for _, table := range []any{&domain.ContainerHost{}, &domain.ServiceContainer{}} {
			if db.Migrator().HasTable(table) {
				continue
			}
			if err := db.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
		return nil
	},
	Down: func(db *gorm.DB) error {
		return db.Migrator().DropTable(&domain.ServiceContainer{}, &domain.ContainerHost{})
	},
}
