package store

import (
	"strings"

	"gorm.io/gorm"
)

// Visitors choose how long these are. PostgreSQL refused the whole entry, and
// those of a SQLite backup, when one was longer than its column.
var auditColumns = []struct{ name, before string }{
	{"request_id", "varchar(64)"},
	{"action", "varchar(128)"},
	{"resource_type", "varchar(128)"},
	{"method", "varchar(16)"},
	{"host", "varchar(255)"},
	{"remote_addr", "varchar(255)"},
	{"user_agent", "varchar(512)"},
}

var auditTextColumns = Migration{
	ID: "0032_audit_text_columns",
	Up: func(db *gorm.DB) error {
		return alterAuditColumns(db, func(name, _ string) string { return name + " TYPE text" })
	},
	Down: func(db *gorm.DB) error {
		return alterAuditColumns(db, func(name, before string) string {
			return name + " TYPE " + before + " USING " + name + "::" + before
		})
	},
}

func alterAuditColumns(db *gorm.DB, change func(name, before string) string) error {
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	changes := make([]string, 0, len(auditColumns))
	for _, column := range auditColumns {
		changes = append(changes, "ALTER COLUMN "+change(column.name, column.before))
	}
	return db.Exec("ALTER TABLE audit_logs " + strings.Join(changes, ", ")).Error
}
