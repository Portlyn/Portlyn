package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var startPageColumns = []struct {
	model       any
	field, name string
}{
	{&domain.PortForward{}, "StartPage", "start_page"},
	{&domain.PortForward{}, "StartPageGroups", "start_page_groups"},
	{&domain.PortForward{}, "StartPageUsers", "start_page_users"},
	{&domain.JoinLink{}, "StartPagePortID", "start_page_port_id"},
	{&domain.JoinGuest{}, "UserID", "user_id"},
}

var startPageIndexes = []struct {
	model any
	field string
}{
	{&domain.JoinLink{}, "StartPagePortID"},
	{&domain.JoinGuest{}, "UserID"},
}

var startPagePorts = Migration{
	ID: "0031_start_page_ports",
	Up: func(db *gorm.DB) error {
		for _, column := range startPageColumns {
			if db.Migrator().HasColumn(column.model, column.name) {
				continue
			}
			if err := db.Migrator().AddColumn(column.model, column.field); err != nil {
				return err
			}
		}
		for _, index := range startPageIndexes {
			if db.Migrator().HasIndex(index.model, index.field) {
				continue
			}
			if err := db.Migrator().CreateIndex(index.model, index.field); err != nil {
				return err
			}
		}
		return nil
	},
	Down: func(db *gorm.DB) error {
		for _, index := range startPageIndexes {
			if err := db.Migrator().DropIndex(index.model, index.field); err != nil {
				return err
			}
		}
		for _, column := range startPageColumns {
			if err := db.Migrator().DropColumn(column.model, column.field); err != nil {
				return err
			}
		}
		return nil
	},
}
