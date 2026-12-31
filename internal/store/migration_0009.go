package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var migration0009 = Migration{
	ID: "0009_session_previous_token",
	Up: func(db *gorm.DB) error {
		for _, column := range []string{"previous_token_hash", "refreshed_at"} {
			if db.Migrator().HasColumn(&domain.Session{}, column) {
				continue
			}
			if err := db.Migrator().AddColumn(&domain.Session{}, column); err != nil {
				return err
			}
		}
		if db.Migrator().HasIndex(&domain.Session{}, "PreviousTokenHash") {
			return nil
		}
		return db.Migrator().CreateIndex(&domain.Session{}, "PreviousTokenHash")
	},
	Down: func(db *gorm.DB) error {
		if err := db.Migrator().DropIndex(&domain.Session{}, "PreviousTokenHash"); err != nil {
			return err
		}
		if err := db.Migrator().DropColumn(&domain.Session{}, "PreviousTokenHash"); err != nil {
			return err
		}
		return db.Migrator().DropColumn(&domain.Session{}, "RefreshedAt")
	},
}
