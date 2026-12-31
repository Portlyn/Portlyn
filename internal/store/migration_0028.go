package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var clientCertificates = Migration{
	ID: "0028_client_certificates",
	Up: func(db *gorm.DB) error {
		for _, table := range []any{&domain.ClientAuthority{}, &domain.ClientCertificate{}} {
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
		return db.Migrator().DropTable(&domain.ClientCertificate{}, &domain.ClientAuthority{})
	},
}
