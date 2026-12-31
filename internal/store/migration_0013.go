package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var dashboardTemporaryHost = Migration{
	ID: "0013_dashboard_temporary_host",
	Up: func(db *gorm.DB) error {
		if db.Migrator().HasColumn(&domain.AppSettings{}, "dashboard_temporary_host") {
			return nil
		}
		return db.Migrator().AddColumn(&domain.AppSettings{}, "DashboardTemporaryHost")
	},
	Down: func(db *gorm.DB) error {
		return db.Migrator().DropColumn(&domain.AppSettings{}, "DashboardTemporaryHost")
	},
}
