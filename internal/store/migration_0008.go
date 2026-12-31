package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var countryDatabaseMigration = Migration{
	ID: "0008_country_database",
	Up: func(db *gorm.DB) error {
		for _, item := range countryDatabaseColumns {
			if db.Migrator().HasColumn(item.model, item.column) {
				continue
			}
			if err := db.Migrator().AddColumn(item.model, item.field); err != nil {
				return err
			}
		}
		return enableCountryDatabaseInUse(db)
	},
	Down: func(db *gorm.DB) error {
		for _, item := range countryDatabaseColumns {
			if err := db.Migrator().DropColumn(item.model, item.field); err != nil {
				return err
			}
		}
		return nil
	},
}

var countryDatabaseColumns = []struct {
	model         any
	field, column string
}{
	{&domain.AppSettings{}, "CountryDatabaseEnabled", "country_database_enabled"},
	{&domain.Service{}, "BlockedASNs", "blocked_asns"},
	{&domain.PortForward{}, "BlockedASNs", "blocked_asns"},
}

// enableCountryDatabaseInUse turns the new switch on where countries are looked
// up already, or should be. Without a file such services refuse everybody.
func enableCountryDatabaseInUse(db *gorm.DB) error {
	var settings domain.AppSettings
	if err := db.Select("id", "GeoIPDBPath").Limit(1).Find(&settings).Error; err != nil || settings.ID == 0 {
		return err
	}
	inUse := settings.GeoIPDBPath != ""
	for _, model := range []any{&domain.Service{}, &domain.PortForward{}} {
		var limited int64
		if err := db.Model(model).Where("allowed_countries NOT IN ('', '[]') OR blocked_countries NOT IN ('', '[]')").Count(&limited).Error; err != nil {
			return err
		}
		inUse = inUse || limited > 0
	}
	if !inUse {
		return nil
	}
	return db.Model(&settings).Update("country_database_enabled", true).Error
}
