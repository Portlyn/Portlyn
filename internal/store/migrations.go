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
	countryDatabaseMigration,
	migration0009,
	nodeTunnelMigration,
	migrationCertificates,
	monitoringMigration,
	dashboardTemporaryHost,
	containersMigration,
	sharedLinksMigration,
	peopleMigration,
	serviceKeysMigration,
	gameServers,
	migration0019,
	serviceDeliveryMigration,
	trafficTotals,
	accessRulesMigration,
	migration0023,
	setupFileMigration,
	terminalMigration,
	appShortcuts,
	devicesOfPeople,
	clientCertificates,
	languages,
	startPagePorts,
	auditTextColumns,
	changesAndSources,
}

// Each migration commits together with its bookkeeping row, so a crash
// mid-upgrade never leaves one half recorded.
func Migrate(ctx context.Context, db *gorm.DB) error {
	if err := migrateList(ctx, withoutNotes(db), migrations); err != nil {
		return err
	}
	if err := noteChanges(db); err != nil {
		return err
	}
	return repairOrphans(ctx, db)
}

// withAnyFields reads whatever columns there are. A migration uses the models
// of today, whose newer columns may only come with a later one.
func withAnyFields(db *gorm.DB) *gorm.DB {
	db = db.Session(&gorm.Session{})
	db.QueryFields = false
	return db
}

func migrateList(ctx context.Context, db *gorm.DB, list []Migration) error {
	db = withAnyFields(db)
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
	return rollbackList(ctx, withoutNotes(db), migrations, id)
}

func rollbackList(ctx context.Context, db *gorm.DB, list []Migration, id string) error {
	db = withAnyFields(db)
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
		return withoutSQLiteForeignKeys(ctx, db, func() error {
			return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				if err := keepSQLiteIndexes(tx, target.Down); err != nil {
					return err
				}
				return tx.Where("id = ?", id).Delete(&SchemaMigration{}).Error
			})
		})
	})
}

// keepSQLiteIndexes puts back what gorm loses. To drop a column on SQLite it
// builds the whole table again, without any of its indexes.
func keepSQLiteIndexes(tx *gorm.DB, down func(*gorm.DB) error) error {
	if tx.Dialector == nil || tx.Dialector.Name() != "sqlite" {
		return down(tx)
	}
	const all = "SELECT name, tbl_name, sql FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL"
	var before []struct{ Name, TblName, SQL string }
	if err := tx.Raw(all).Scan(&before).Error; err != nil {
		return fmt.Errorf("read indexes: %w", err)
	}
	columns := make(map[string][]string, len(before))
	for _, index := range before {
		var names []string
		if err := tx.Raw("SELECT name FROM pragma_index_info(?)", index.Name).Scan(&names).Error; err != nil {
			return fmt.Errorf("read index %s: %w", index.Name, err)
		}
		columns[index.Name] = names
	}
	if err := down(tx); err != nil {
		return err
	}
	for _, index := range before {
		var there, left int64
		if err := tx.Raw("SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?", index.Name).Scan(&there).Error; err != nil {
			return err
		}
		if err := tx.Raw("SELECT COUNT(*) FROM pragma_table_info(?) WHERE name IN ?", index.TblName, columns[index.Name]).Scan(&left).Error; err != nil {
			return err
		}
		if there > 0 || left == 0 || int(left) < len(columns[index.Name]) {
			continue
		}
		if err := tx.Exec(index.SQL).Error; err != nil {
			return fmt.Errorf("restore index %s: %w", index.Name, err)
		}
	}
	return nil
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
