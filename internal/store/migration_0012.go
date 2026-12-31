package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var monitoringMigration = Migration{
	ID: "0012_monitoring",
	Up: func(db *gorm.DB) error {
		for _, table := range []any{&domain.MonitorState{}, &domain.UptimeHour{}} {
			if db.Migrator().HasTable(table) {
				continue
			}
			if err := db.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
		if db.Migrator().HasColumn(&domain.AppSettings{}, "alert_emails") {
			return nil
		}
		return db.Migrator().AddColumn(&domain.AppSettings{}, "AlertEmails")
	},
	Down: func(db *gorm.DB) error {
		if err := db.Migrator().DropColumn(&domain.AppSettings{}, "AlertEmails"); err != nil {
			return err
		}
		return db.Migrator().DropTable(&domain.UptimeHour{}, &domain.MonitorState{})
	},
}
