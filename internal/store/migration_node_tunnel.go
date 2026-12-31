package store

import (
	"fmt"
	"slices"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var nodeTunnelColumns = []struct {
	model any
	field string
}{
	{&domain.Node{}, "LocalNetworks"},
	{&domain.Node{}, "Platform"},
	{&domain.Node{}, "TunnelRevokedAt"},
	{&domain.Client{}, "Networks"},
	{&domain.Client{}, "IssuedConfig"},
	{&domain.NodeEnrollmentToken{}, "NodeID"},
	{&domain.NodeEnrollmentToken{}, "LastAttemptAt"},
	{&domain.NodeEnrollmentToken{}, "LastAttemptName"},
	{&domain.NodeEnrollmentToken{}, "LastAttemptError"},
}

var nodeTunnelMigration = Migration{
	ID: "0010_node_tunnel",
	Up: func(db *gorm.DB) error {
		for _, column := range nodeTunnelColumns {
			if db.Migrator().HasColumn(column.model, column.field) {
				continue
			}
			if err := db.Migrator().AddColumn(column.model, column.field); err != nil {
				return err
			}
		}
		if !db.Migrator().HasIndex(&domain.NodeEnrollmentToken{}, "NodeID") {
			if err := db.Migrator().CreateIndex(&domain.NodeEnrollmentToken{}, "NodeID"); err != nil {
				return err
			}
		}
		return assumeIssuedConfigsAreCurrent(db)
	},
	Down: func(db *gorm.DB) error {
		if err := db.Migrator().DropIndex(&domain.NodeEnrollmentToken{}, "NodeID"); err != nil {
			return err
		}
		for _, column := range slices.Backward(nodeTunnelColumns) {
			if err := db.Migrator().DropColumn(column.model, column.field); err != nil {
				return err
			}
		}
		return nil
	},
}

// Nobody recorded what existing devices were set up with. Taking today's
// values lets the hub notice when they change from here on.
func assumeIssuedConfigsAreCurrent(db *gorm.DB) error {
	var settings []domain.AppSettings
	if err := db.Select("tunnel_server_public_key", "tunnel_server_endpoint", "tunnel_listen_port").Limit(1).Find(&settings).Error; err != nil {
		return fmt.Errorf("read tunnel settings: %w", err)
	}
	if len(settings) == 0 || settings[0].TunnelServerPublicKey == "" || settings[0].TunnelServerEndpoint == "" {
		return nil
	}
	var clients []domain.Client
	if err := db.Select("id", "wg_tunnel_ip").Where("wg_public_key <> ?", "").Find(&clients).Error; err != nil {
		return fmt.Errorf("read devices: %w", err)
	}
	for _, client := range clients {
		issued := domain.IssuedConfig(&settings[0], client.WGTunnelIP)
		if err := db.Model(&domain.Client{}).Where("id = ?", client.ID).UpdateColumn("issued_config", issued).Error; err != nil {
			return fmt.Errorf("mark device configs: %w", err)
		}
	}
	return nil
}
