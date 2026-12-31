package store

import (
	"slices"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var deviceColumns = []struct {
	model any
	field string
}{
	{&domain.Client{}, "UserID"},
	{&domain.Client{}, "Ports"},
	{&domain.Service{}, "DevicesOnly"},
	{&domain.Service{}, "DeviceSignInDisabled"},
	{&domain.AppSettings{}, "TunnelDNSEnabled"},
	{&domain.AppSettings{}, "TunnelDNSResolver"},
	{&domain.AppSettings{}, "DevicesPerPerson"},
}

var devicesOfPeople = Migration{
	ID: "0027_devices_of_people",
	Up: func(db *gorm.DB) error {
		for _, column := range deviceColumns {
			if db.Migrator().HasColumn(column.model, column.field) {
				continue
			}
			if err := db.Migrator().AddColumn(column.model, column.field); err != nil {
				return err
			}
		}
		if db.Migrator().HasIndex(&domain.Client{}, "UserID") {
			return nil
		}
		return db.Migrator().CreateIndex(&domain.Client{}, "UserID")
	},
	Down: func(db *gorm.DB) error {
		if err := db.Migrator().DropIndex(&domain.Client{}, "UserID"); err != nil {
			return err
		}
		for _, column := range slices.Backward(deviceColumns) {
			if err := db.Migrator().DropColumn(column.model, column.field); err != nil {
				return err
			}
		}
		return nil
	},
}
