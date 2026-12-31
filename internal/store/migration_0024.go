package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var setupFileMigration = Migration{
	ID: "0024_setup_file",
	Up: func(db *gorm.DB) error {
		if db.Migrator().HasTable(&domain.SetupFileEntry{}) {
			return nil
		}
		return db.Migrator().CreateTable(&domain.SetupFileEntry{})
	},
	Down: func(db *gorm.DB) error {
		return db.Migrator().DropTable(&domain.SetupFileEntry{})
	},
}
