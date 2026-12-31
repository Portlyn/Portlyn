package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var terminalMigration = Migration{
	ID: "0025_terminal_sessions",
	Up: func(db *gorm.DB) error {
		for _, table := range []any{&domain.TerminalSession{}, &domain.ServiceHostKey{}} {
			if db.Migrator().HasTable(table) {
				continue
			}
			if err := db.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
		return nil
	},
	Down: func(db *gorm.DB) error {
		return db.Migrator().DropTable(&domain.ServiceHostKey{}, &domain.TerminalSession{})
	},
}
