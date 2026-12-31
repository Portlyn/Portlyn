package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var sourcesOfVisits = []string{"SourceID", "SourceName"}

var changesAndSources = Migration{
	ID: "0033_changes_and_sources_of_visits",
	Up: func(db *gorm.DB) error {
		for _, field := range sourcesOfVisits {
			if db.Migrator().HasColumn(&domain.Visit{}, field) {
				continue
			}
			if err := db.Migrator().AddColumn(&domain.Visit{}, field); err != nil {
				return err
			}
		}
		return db.AutoMigrate(&change{})
	},
	Down: func(db *gorm.DB) error {
		for _, field := range sourcesOfVisits {
			if err := db.Migrator().DropColumn(&domain.Visit{}, field); err != nil {
				return err
			}
		}
		return db.Migrator().DropTable(&change{})
	},
}
