package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var peopleMigration = Migration{ID: "0016_people", Up: addPeople, Down: dropPeople}

var peopleColumns = []struct {
	model         any
	field, column string
}{
	{&domain.Service{}, "AllowedUsers", "allowed_users"},
	{&domain.User{}, "WebAuthnHandle", "webauthn_handle"},
	{&domain.User{}, "EmailSelfChosen", "email_self_chosen"},
}

func addPeople(db *gorm.DB) error {
	for _, table := range []any{&domain.Invitation{}, &domain.AccessRequest{}} {
		if db.Migrator().HasTable(table) {
			continue
		}
		if err := db.Migrator().CreateTable(table); err != nil {
			return err
		}
	}
	for _, item := range peopleColumns {
		if db.Migrator().HasColumn(item.model, item.column) {
			continue
		}
		if err := db.Migrator().AddColumn(item.model, item.field); err != nil {
			return err
		}
	}
	return nil
}

func dropPeople(db *gorm.DB) error {
	for _, item := range peopleColumns {
		if err := db.Migrator().DropColumn(item.model, item.field); err != nil {
			return err
		}
	}
	return db.Migrator().DropTable(&domain.AccessRequest{}, &domain.Invitation{})
}
