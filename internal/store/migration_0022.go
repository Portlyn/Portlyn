package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var accessRuleTables = []any{&domain.NamedNetwork{}, &domain.NodeAddress{}, &domain.Lockdown{}}

var accessRuleColumns = []struct {
	model         any
	field, column string
}{
	{&domain.ServiceGroup{}, "AccessRules", "access_rules"},
	{&domain.Service{}, "StaysOpen", "stays_open"},
	{&domain.PortForward{}, "StaysOpen", "stays_open"},
}

var accessRulesMigration = Migration{
	ID: "0022_access_rules_and_lockdown",
	Up: func(db *gorm.DB) error {
		for _, table := range accessRuleTables {
			if db.Migrator().HasTable(table) {
				continue
			}
			if err := db.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
		for _, item := range accessRuleColumns {
			if db.Migrator().HasColumn(item.model, item.column) {
				continue
			}
			if err := db.Migrator().AddColumn(item.model, item.field); err != nil {
				return err
			}
		}
		return nil
	},
	Down: func(db *gorm.DB) error {
		for _, item := range accessRuleColumns {
			if err := db.Migrator().DropColumn(item.model, item.field); err != nil {
				return err
			}
		}
		return db.Migrator().DropTable(accessRuleTables...)
	},
}
