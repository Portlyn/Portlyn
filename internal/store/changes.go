package store

import (
	"context"
	"slices"

	"gorm.io/gorm"
)

// change is one row for every write that decides who gets in and to what. Hubs
// see by it that they have to look again. Rows instead of a single counter,
// because on PostgreSQL everybody who saves something would wait for its lock.
type change struct {
	ID uint `gorm:"primaryKey"`
}

func (change) TableName() string { return "changes" }

const (
	keptChanges = 100
	withoutNote = "portlyn:without_note"
)

// decisive names the tables that count, with the columns that are only
// bookkeeping.
var decisive = map[string][]string{
	"api_tokens":                {"last_used_at"},
	"app_settings":              nil,
	"client_authorities":        nil,
	"client_certificates":       {"last_used_at", "file_encrypted", "file_token_hash", "file_until"},
	"clients":                   {"wg_last_handshake", "wg_rx_bytes", "wg_tx_bytes", "tunnel_status", "issued_config"},
	"domains":                   nil,
	"group_memberships":         nil,
	"groups":                    nil,
	"join_links":                nil,
	"named_networks":            nil,
	"port_forwards":             nil,
	"service_group_memberships": nil,
	"service_groups":            nil,
	"service_keys":              {"last_used_at"},
	"service_targets":           {"woken_at", "wake_missed"},
	"services":                  nil,
	"sign_in_providers":         {"seen_values", "last_tested_at", "last_test_result", "end_session_url"},
	"users":                     {"last_login_at", "language", "mfa_last_totp_counter"},
	"nodes": {"last_heartbeat_at", "last_seen_at", "status", "last_heartbeat_ip", "last_heartbeat_code", "last_heartbeat_error",
		"heartbeat_failed_at", "heartbeat_version", "version", "load", "bandwidth_in_kbps", "bandwidth_out_kbps", "wg_last_handshake",
		"wg_rx_bytes", "wg_tx_bytes", "tunnel_status", "local_networks", "platform"},
}

// ending names the tables that are written all the time and count only when one
// of their rows ends.
var ending = map[string]string{
	"join_guests":    "removed",
	"sessions":       "revoked_at",
	"service_visits": "ended_at",
}

// noteChanges is for the end of the migrations, the table has to be there.
func noteChanges(db *gorm.DB) error {
	const name = "portlyn:note_change"
	if db.Callback().Create().Get(name) != nil {
		return nil
	}
	const commit = "gorm:commit_or_rollback_transaction"
	if err := db.Callback().Create().After("gorm:create").Before(commit).Register(name, noteChange(func(tx *gorm.DB) bool {
		_, ok := decisive[tx.Statement.Table]
		return ok
	})); err != nil {
		return err
	}
	if err := db.Callback().Update().After("gorm:update").Before(commit).Register(name, noteChange(updateMatters)); err != nil {
		return err
	}
	return db.Callback().Delete().After("gorm:delete").Before(commit).Register(name, noteChange(func(tx *gorm.DB) bool {
		_, ok := decisive[tx.Statement.Table]
		return ok
	}))
}

func noteChange(matters func(*gorm.DB) bool) func(*gorm.DB) {
	return func(tx *gorm.DB) {
		if tx.Error != nil || tx.DryRun || tx.RowsAffected == 0 || !matters(tx) {
			return
		}
		if _, silent := tx.Get(withoutNote); silent {
			return
		}
		if err := tx.Session(&gorm.Session{NewDB: true, SkipDefaultTransaction: true}).Create(&change{}).Error; err != nil {
			_ = tx.AddError(err)
		}
	}
}

func updateMatters(tx *gorm.DB) bool {
	table := tx.Statement.Table
	written := writtenColumns(tx.Statement)
	if column, ok := ending[table]; ok {
		return slices.Contains(written, column)
	}
	bookkeeping, ok := decisive[table]
	return ok && (written == nil || slices.ContainsFunc(written, func(column string) bool {
		return column != "updated_at" && !slices.Contains(bookkeeping, column)
	}))
}

// writtenColumns is nil when the whole row is written.
func writtenColumns(statement *gorm.Statement) []string {
	var names []string
	if values, ok := statement.Dest.(map[string]any); ok {
		for name := range values {
			names = append(names, name)
		}
	} else if !slices.Contains(statement.Selects, "*") {
		names = slices.Clone(statement.Selects)
	}
	for i, name := range names {
		if statement.Schema != nil {
			if field := statement.Schema.LookUpField(name); field != nil {
				names[i] = field.DBName
			}
		}
	}
	return names
}

func withoutNotes(db *gorm.DB) *gorm.DB {
	return db.Set(withoutNote, true).Session(&gorm.Session{})
}

// ChangeStamp is another one after every change.
type ChangeStamp struct {
	Count int64
	Last  uint
}

type ChangeStore struct {
	db *gorm.DB
}

func NewChangeStore(db *gorm.DB) *ChangeStore {
	return &ChangeStore{db: db}
}

// Stamp also counts, because on PostgreSQL a lower number can be committed after
// a higher one.
func (s *ChangeStore) Stamp(ctx context.Context) (ChangeStamp, error) {
	var stamp ChangeStamp
	err := s.db.WithContext(ctx).Model(&change{}).Select("COUNT(*) AS count, COALESCE(MAX(id), 0) AS last").Scan(&stamp).Error
	if err == nil && stamp.Count > 2*keptChanges {
		err = s.db.WithContext(ctx).Where("id <= ?", stamp.Last-keptChanges).Delete(&change{}).Error
	}
	return stamp, err
}
