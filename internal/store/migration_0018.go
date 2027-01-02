package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var gameServerColumns = []struct{ column, field string }{
	{"game", "Game"},
	{"hostname", "Hostname"},
	{"join_required", "JoinRequired"},
	{"proxy_protocol_version", "ProxyProtocolVersion"},
}

var gameServers = Migration{
	ID: "0018_game_servers",
	Up: func(db *gorm.DB) error {
		for _, item := range gameServerColumns {
			if db.Migrator().HasColumn(&domain.PortForward{}, item.column) {
				continue
			}
			if err := db.Migrator().AddColumn(&domain.PortForward{}, item.field); err != nil {
				return err
			}
		}
		for _, table := range []any{&domain.JoinLink{}, &domain.JoinLinkPort{}, &domain.JoinGuest{}} {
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
		if err := db.Migrator().DropTable(&domain.JoinGuest{}, &domain.JoinLinkPort{}, &domain.JoinLink{}); err != nil {
			return err
		}
		for _, item := range gameServerColumns {
			if err := db.Migrator().DropColumn(&domain.PortForward{}, item.field); err != nil {
				return err
			}
		}
		return nil
	},
}
