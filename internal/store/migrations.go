package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

type SchemaMigration struct {
	ID        string    `gorm:"primaryKey;size:128" json:"id"`
	AppliedAt time.Time `gorm:"not null" json:"applied_at"`
}

func (SchemaMigration) TableName() string { return "schema_migrations" }

type Migration struct {
	ID   string
	Up   func(*gorm.DB) error
	Down func(*gorm.DB) error
}

type MigrationState struct {
	ID        string     `json:"id"`
	Applied   bool       `json:"applied"`
	AppliedAt *time.Time `json:"applied_at,omitempty"`
}

var ErrNoRollback = errors.New("migration cannot be rolled back")

var ErrMigrationNotApplied = errors.New("migration was not applied")

// Arbitrary but fixed, so every instance competes for the same lock.
const migrationLockKey int64 = 6013274119057

// Append-only and ordered. Never edit an ID or the body of a shipped migration.
var migrations = []Migration{
	{
		ID: "0001_baseline_schema",
		Up: func(db *gorm.DB) error {
			return db.AutoMigrate(
				&domain.User{},
				&domain.APIToken{},
				&domain.Group{},
				&domain.GroupMembership{},
				&domain.Node{},
				&domain.NodeEnrollmentToken{},
				&domain.Client{},
				&domain.Domain{},
				&domain.Certificate{},
				&domain.CertificateSAN{},
				&domain.DNSProvider{},
				&domain.ServiceGroup{},
				&domain.ServiceGroupMembership{},
				&domain.Service{},
				&domain.LoginToken{},
				&domain.Session{},
				&domain.AuditLog{},
				&domain.AppSettings{},
				&domain.StoredTLSCertificate{},
				&domain.DistributedKV{},
				&domain.DistributedLock{},
				&domain.AuditWebhook{},
				&domain.UserCredential{},
				&domain.ServiceExposureReport{},
			)
		},
	},
	{
		ID: "0002_service_enabled",
		Up: func(db *gorm.DB) error {
			if db.Migrator().HasColumn(&domain.Service{}, "enabled") {
				return nil
			}
			if err := db.Migrator().AddColumn(&domain.Service{}, "Enabled"); err != nil {
				return err
			}
			return db.Model(&domain.Service{}).Where("enabled IS NULL").Update("enabled", true).Error
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropColumn(&domain.Service{}, "Enabled")
		},
	},
	{
		ID: "0003_service_access_rules",
		Up: func(db *gorm.DB) error {
			if db.Migrator().HasColumn(&domain.Service{}, "access_rules") {
				return nil
			}
			return db.Migrator().AddColumn(&domain.Service{}, "AccessRules")
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropColumn(&domain.Service{}, "AccessRules")
		},
	},
	{
		ID: "0004_app_settings_update_check",
		Up: func(db *gorm.DB) error {
			if db.Migrator().HasColumn(&domain.AppSettings{}, "update_check_disabled") {
				return nil
			}
			return db.Migrator().AddColumn(&domain.AppSettings{}, "UpdateCheckDisabled")
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropColumn(&domain.AppSettings{}, "UpdateCheckDisabled")
		},
	},
	{
		ID: "0005_service_login_hosts",
		Up: func(db *gorm.DB) error {
			if db.Migrator().HasColumn(&domain.Service{}, "login_hosts") {
				return nil
			}
			return db.Migrator().AddColumn(&domain.Service{}, "LoginHosts")
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropColumn(&domain.Service{}, "LoginHosts")
		},
	},
	{
		ID: "0006_certificate_retry_state",
		Up: func(db *gorm.DB) error {
			if !db.Migrator().HasColumn(&domain.Certificate{}, "failure_count") {
				if err := db.Migrator().AddColumn(&domain.Certificate{}, "FailureCount"); err != nil {
					return err
				}
			}
			if !db.Migrator().HasColumn(&domain.Certificate{}, "next_attempt_at") {
				if err := db.Migrator().AddColumn(&domain.Certificate{}, "NextAttemptAt"); err != nil {
					return err
				}
			}
			if db.Migrator().HasIndex(&domain.Certificate{}, "NextAttemptAt") {
				return nil
			}
			return db.Migrator().CreateIndex(&domain.Certificate{}, "NextAttemptAt")
		},
		Down: func(db *gorm.DB) error {
			if err := db.Migrator().DropColumn(&domain.Certificate{}, "NextAttemptAt"); err != nil {
				return err
			}
			return db.Migrator().DropColumn(&domain.Certificate{}, "FailureCount")
		},
	},
	{
		ID: "0007_port_forwards",
		Up: func(db *gorm.DB) error {
			if db.Migrator().HasTable(&domain.PortForward{}) {
				return nil
			}
			return db.Migrator().CreateTable(&domain.PortForward{})
		},
		Down: func(db *gorm.DB) error {
			return db.Migrator().DropTable(&domain.PortForward{})
		},
	},
	{
		ID: "0008_country_database",
		Up: func(db *gorm.DB) error {
			for _, item := range countryDatabaseColumns {
				if db.Migrator().HasColumn(item.model, item.column) {
					continue
				}
				if err := db.Migrator().AddColumn(item.model, item.field); err != nil {
					return err
				}
			}
			return enableCountryDatabaseInUse(db)
		},
		Down: func(db *gorm.DB) error {
			for _, item := range countryDatabaseColumns {
				if err := db.Migrator().DropColumn(item.model, item.field); err != nil {
					return err
				}
			}
			return nil
		},
	},
	{
		ID: "0009_session_previous_token",
		Up: func(db *gorm.DB) error {
			for _, column := range []string{"previous_token_hash", "refreshed_at"} {
				if db.Migrator().HasColumn(&domain.Session{}, column) {
					continue
				}
				if err := db.Migrator().AddColumn(&domain.Session{}, column); err != nil {
					return err
				}
			}
			if db.Migrator().HasIndex(&domain.Session{}, "PreviousTokenHash") {
				return nil
			}
			return db.Migrator().CreateIndex(&domain.Session{}, "PreviousTokenHash")
		},
		Down: func(db *gorm.DB) error {
			if err := db.Migrator().DropIndex(&domain.Session{}, "PreviousTokenHash"); err != nil {
				return err
			}
			if err := db.Migrator().DropColumn(&domain.Session{}, "PreviousTokenHash"); err != nil {
				return err
			}
			return db.Migrator().DropColumn(&domain.Session{}, "RefreshedAt")
		},
	},
	nodeTunnelMigration,
	certificatesByThemselves,
	{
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
	},
	appShortcuts,
	clientCertificates,
}

var countryDatabaseColumns = []struct {
	model         any
	field, column string
}{
	{&domain.AppSettings{}, "CountryDatabaseEnabled", "country_database_enabled"},
	{&domain.Service{}, "BlockedASNs", "blocked_asns"},
	{&domain.PortForward{}, "BlockedASNs", "blocked_asns"},
}

// enableCountryDatabaseInUse turns the new switch on where countries are looked
// up already, or should be. Without a file such services refuse everybody.
func enableCountryDatabaseInUse(db *gorm.DB) error {
	var settings domain.AppSettings
	if err := db.Select("id", "GeoIPDBPath").Limit(1).Find(&settings).Error; err != nil || settings.ID == 0 {
		return err
	}
	inUse := settings.GeoIPDBPath != ""
	for _, model := range []any{&domain.Service{}, &domain.PortForward{}} {
		var limited int64
		if err := db.Model(model).Where("allowed_countries NOT IN ('', '[]') OR blocked_countries NOT IN ('', '[]')").Count(&limited).Error; err != nil {
			return err
		}
		inUse = inUse || limited > 0
	}
	if !inUse {
		return nil
	}
	return db.Model(&settings).Update("country_database_enabled", true).Error
}

// Each migration commits together with its bookkeeping row, so a crash
// mid-upgrade never leaves one half recorded.
func Migrate(ctx context.Context, db *gorm.DB) error {
	if err := migrateList(ctx, db, migrations); err != nil {
		return err
	}
	return repairOrphans(ctx, db)
}

func migrateList(ctx context.Context, db *gorm.DB, list []Migration) error {
	return withMigrationLock(ctx, db, func() error {
		return withoutSQLiteForeignKeys(ctx, db, func() error {
			if err := db.WithContext(ctx).AutoMigrate(&SchemaMigration{}); err != nil {
				return fmt.Errorf("create schema_migrations: %w", err)
			}
			applied, err := appliedMigrations(ctx, db)
			if err != nil {
				return err
			}
			for _, m := range list {
				if _, done := applied[m.ID]; done {
					continue
				}
				if err := runMigration(ctx, db, m); err != nil {
					return fmt.Errorf("migration %s: %w", m.ID, err)
				}
			}
			return nil
		})
	})
}

func withoutSQLiteForeignKeys(ctx context.Context, db *gorm.DB, fn func() error) (err error) {
	if db.Dialector == nil || db.Dialector.Name() != "sqlite" {
		return fn()
	}
	if offErr := db.WithContext(ctx).Exec("PRAGMA foreign_keys = OFF").Error; offErr != nil {
		return fmt.Errorf("disable foreign keys: %w", offErr)
	}
	defer func() {
		onErr := db.Exec("PRAGMA foreign_keys = ON").Error
		if err == nil && onErr != nil {
			err = fmt.Errorf("re-enable foreign keys: %w", onErr)
		}
	}()
	before, err := countViolations(ctx, db)
	if err != nil {
		return err
	}
	if err = fn(); err != nil {
		return err
	}
	after, err := countViolations(ctx, db)
	if err != nil {
		return err
	}
	if after > before {
		return fmt.Errorf("migration left %d foreign key violations behind", after-before)
	}
	return nil
}

func countViolations(ctx context.Context, db *gorm.DB) (int64, error) {
	var violations int64
	if err := db.WithContext(ctx).Raw("SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&violations).Error; err != nil {
		return 0, fmt.Errorf("foreign key check: %w", err)
	}
	return violations, nil
}

// repairOrphans removes what earlier versions left behind: they lost
// foreign_keys = ON as soon as the pool renewed its connection.
func repairOrphans(ctx context.Context, db *gorm.DB) error {
	if db.Dialector == nil || db.Dialector.Name() != "sqlite" {
		return nil
	}
	violations, err := countViolations(ctx, db)
	if err != nil || violations == 0 {
		return err
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, statement := range []string{
			"DELETE FROM sessions WHERE user_id NOT IN (SELECT id FROM users)",
			"DELETE FROM login_tokens WHERE user_id NOT IN (SELECT id FROM users)",
			"DELETE FROM service_group_memberships WHERE service_id NOT IN (SELECT id FROM services) OR service_group_id NOT IN (SELECT id FROM service_groups)",
			"DELETE FROM certificate_sans WHERE certificate_id NOT IN (SELECT id FROM certificates)",
			"UPDATE certificates SET dns_provider_id = NULL WHERE dns_provider_id NOT IN (SELECT id FROM dns_providers)",
			// Without its node a target like 127.0.0.1 would mean the hub itself.
			"UPDATE services SET node_id = NULL, enabled = 0 WHERE node_id NOT IN (SELECT id FROM nodes)",
		} {
			if err := tx.Exec(statement).Error; err != nil {
				return fmt.Errorf("repair orphaned rows: %w", err)
			}
		}
		return nil
	})
}

func Rollback(ctx context.Context, db *gorm.DB, id string) error {
	return rollbackList(ctx, db, migrations, id)
}

func rollbackList(ctx context.Context, db *gorm.DB, list []Migration, id string) error {
	return withMigrationLock(ctx, db, func() error {
		if err := db.WithContext(ctx).AutoMigrate(&SchemaMigration{}); err != nil {
			return fmt.Errorf("create schema_migrations: %w", err)
		}
		var target *Migration
		for i := range list {
			if list[i].ID == id {
				target = &list[i]
				break
			}
		}
		if target == nil {
			return fmt.Errorf("unknown migration %q", id)
		}
		applied, err := appliedMigrations(ctx, db)
		if err != nil {
			return err
		}
		if _, done := applied[id]; !done {
			return fmt.Errorf("%s: %w", id, ErrMigrationNotApplied)
		}
		if target.Down == nil {
			return fmt.Errorf("%s: %w", id, ErrNoRollback)
		}
		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := target.Down(tx); err != nil {
				return err
			}
			return tx.Where("id = ?", id).Delete(&SchemaMigration{}).Error
		})
	})
}

func Status(ctx context.Context, db *gorm.DB) ([]MigrationState, error) {
	return statusList(ctx, db, migrations)
}

func statusList(ctx context.Context, db *gorm.DB, list []Migration) ([]MigrationState, error) {
	if err := db.WithContext(ctx).AutoMigrate(&SchemaMigration{}); err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}
	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		return nil, err
	}
	states := make([]MigrationState, 0, len(list))
	for _, m := range list {
		state := MigrationState{ID: m.ID}
		if at, done := applied[m.ID]; done {
			state.Applied = true
			appliedAt := at
			state.AppliedAt = &appliedAt
		}
		states = append(states, state)
	}
	return states, nil
}

func Pending(ctx context.Context, db *gorm.DB) ([]string, error) {
	states, err := Status(ctx, db)
	if err != nil {
		return nil, err
	}
	var pending []string
	for _, state := range states {
		if !state.Applied {
			pending = append(pending, state.ID)
		}
	}
	return pending, nil
}

func runMigration(ctx context.Context, db *gorm.DB, m Migration) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := m.Up(tx); err != nil {
			return err
		}
		return tx.Create(&SchemaMigration{ID: m.ID, AppliedAt: time.Now().UTC()}).Error
	})
}

func appliedMigrations(ctx context.Context, db *gorm.DB) (map[string]time.Time, error) {
	var rows []SchemaMigration
	if err := db.WithContext(ctx).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	applied := make(map[string]time.Time, len(rows))
	for _, row := range rows {
		applied[row.ID] = row.AppliedAt
	}
	return applied, nil
}

// SQLite has a single writer, so only Postgres needs the lock.
func withMigrationLock(ctx context.Context, db *gorm.DB, fn func() error) error {
	if db.Dialector == nil || db.Dialector.Name() != "postgres" {
		return fn()
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", migrationLockKey)
	}()

	return fn()
}
