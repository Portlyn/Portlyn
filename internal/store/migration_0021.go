package store

import (
	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var trafficSettings = []struct{ field, column string }{
	{"RequestLogDisabled", "request_log_disabled"},
	{"RequestLogDays", "request_log_days"},
	{"RequestLogAddresses", "request_log_addresses"},
	{"TrafficLimitGB", "traffic_limit_gb"},
}

var trafficTotals = Migration{ID: "0021_traffic", Up: addTraffic, Down: dropTraffic}

func addTraffic(db *gorm.DB) error {
	for _, table := range []any{&domain.TrafficHour{}, &domain.TrafficVisitors{}} {
		if db.Migrator().HasTable(table) {
			continue
		}
		if err := db.Migrator().CreateTable(table); err != nil {
			return err
		}
	}
	for _, item := range trafficSettings {
		if db.Migrator().HasColumn(&domain.AppSettings{}, item.column) {
			continue
		}
		if err := db.Migrator().AddColumn(&domain.AppSettings{}, item.field); err != nil {
			return err
		}
	}
	return nil
}

func dropTraffic(db *gorm.DB) error {
	for _, item := range trafficSettings {
		if err := db.Migrator().DropColumn(&domain.AppSettings{}, item.field); err != nil {
			return err
		}
	}
	return db.Migrator().DropTable(&domain.TrafficVisitors{}, &domain.TrafficHour{})
}
