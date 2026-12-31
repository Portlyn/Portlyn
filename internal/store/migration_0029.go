package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var languages = Migration{
	ID: "0029_languages",
	Up: func(db *gorm.DB) error {
		for _, column := range languageColumns {
			if db.Migrator().HasColumn(column.model, column.name) {
				continue
			}
			if err := db.Migrator().AddColumn(column.model, column.field); err != nil {
				return err
			}
		}
		return nil
	},
	Down: func(db *gorm.DB) error {
		for _, column := range languageColumns {
			if err := db.Migrator().DropColumn(column.model, column.field); err != nil {
				return err
			}
		}
		return nil
	},
}

var languageColumns = []struct {
	model       any
	field, name string
}{
	{&domain.User{}, "Language", "language"},
	{&domain.AppSettings{}, "AuthTexts", "auth_texts"},
}
