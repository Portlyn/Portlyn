package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var certificatesByThemselves = Migration{
	ID: "0011_certificates_by_themselves",
	Up: func(db *gorm.DB) error {
		for _, column := range certificateColumns {
			if db.Migrator().HasColumn(column.model, column.name) {
				continue
			}
			if err := db.Migrator().AddColumn(column.model, column.name); err != nil {
				return err
			}
		}
		if !db.Migrator().HasIndex(&domain.Domain{}, "DNSProviderID") {
			if err := db.Migrator().CreateIndex(&domain.Domain{}, "DNSProviderID"); err != nil {
				return err
			}
		}
		// Earlier versions renewed imported certificates like their own.
		return db.Exec(`UPDATE certificates SET imported = ?, is_auto_renew = ?, next_attempt_at = NULL
			WHERE LOWER(primary_domain) IN (SELECT domain FROM stored_tls_certificates WHERE issuer_key = ?)`,
			true, false, domain.ImportedIssuerKey).Error
	},
	Down: func(db *gorm.DB) error {
		for _, column := range certificateColumns {
			if err := db.Migrator().DropColumn(column.model, column.name); err != nil {
				return err
			}
		}
		return nil
	},
}

var certificateColumns = []struct {
	model any
	name  string
}{
	{&domain.Certificate{}, "Imported"},
	{&domain.Certificate{}, "Step"},
	{&domain.Certificate{}, "FailureCode"},
	{&domain.Domain{}, "DNSProviderID"},
	{&domain.DNSProvider{}, "Zones"},
	{&domain.AppSettings{}, "RedirectHTTPToHTTPS"},
	{&domain.AppSettings{}, "ACMEEmail"},
	{&domain.AppSettings{}, "PublicAddresses"},
}
