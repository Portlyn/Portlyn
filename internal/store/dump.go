package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"

	"portlyn/internal/domain"
)

// models lists every table that belongs into a backup. What others refer to
// comes first.
func models() []any {
	return []any{
		&domain.User{},
		&domain.APIToken{},
		&domain.Group{},
		&domain.GroupMembership{},
		&domain.SignInProvider{},
		&domain.UserIdentity{},
		&domain.Node{},
		&domain.NodeEnrollmentToken{},
		&domain.Client{},
		&domain.Domain{},
		&domain.DNSProvider{},
		&domain.Certificate{},
		&domain.CertificateSAN{},
		&domain.ServiceGroup{},
		&domain.Service{},
		&domain.ServiceTarget{},
		&domain.ServiceGroupMembership{},
		&domain.PortForward{},
		&domain.JoinLink{},
		&domain.JoinLinkPort{},
		&domain.JoinGuest{},
		&domain.LoginToken{},
		&domain.Session{},
		&domain.AuditLog{},
		&domain.AppSettings{},
		&domain.StoredTLSCertificate{},
		&domain.DistributedKV{},
		&domain.AuditWebhook{},
		&domain.UserCredential{},
		&domain.ServiceExposureReport{},
		&domain.MonitorState{},
		&domain.UptimeHour{},
		&domain.AppShortcut{},
		&domain.SharedLink{},
		&domain.Visit{},
		&domain.ServiceKey{},
		&domain.ClientAuthority{},
		&domain.ClientCertificate{},
		&domain.NamedNetwork{},
		&domain.NodeAddress{},
		&domain.Lockdown{},
		&domain.ContainerHost{},
		&domain.ServiceContainer{},
		&domain.TerminalSession{},
		&domain.ServiceHostKey{},
		&domain.Invitation{},
		&domain.AccessRequest{},
		&domain.TrafficHour{},
		&domain.TrafficVisitors{},
		&domain.SetupFileEntry{},
	}
}

// notDumped is state of the running hub that means nothing elsewhere.
var notDumped = []string{"schema_migrations", "distributed_locks", "sqlite_sequence", "changes"}

// Row is one record as the database driver returns it.
type Row map[string]any

func schemas(db *gorm.DB) ([]*schema.Schema, error) {
	out := make([]*schema.Schema, 0, len(models()))
	for _, model := range models() {
		statement := &gorm.Statement{DB: db}
		if err := statement.Parse(model); err != nil {
			return nil, err
		}
		out = append(out, statement.Schema)
	}
	return out, nil
}

// AppliedMigrations names the migrations a database has seen.
func AppliedMigrations(ctx context.Context, db *gorm.DB) ([]string, error) {
	applied, err := appliedMigrations(ctx, db)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(applied))
	for id := range applied {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}

// Dump hands every record to emit, all from the same moment.
func Dump(ctx context.Context, db *gorm.DB, emit func(table string, row Row) error) error {
	tables, err := schemas(db)
	if err != nil {
		return err
	}
	options := &sql.TxOptions{ReadOnly: true}
	if db.Dialector.Name() == "postgres" {
		options = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	} else {
		reader, done, err := besideSQLite(ctx, db)
		if err != nil {
			return err
		}
		defer done()
		db = reader
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, table := range tables {
			if err := dumpTable(tx, table.Table, emit); err != nil {
				return fmt.Errorf("read %s: %w", table.Table, err)
			}
		}
		return nil
	}, options)
}

// besideSQLite opens the same database once more for reading. The hub has one
// connection only, and everybody would wait until a slow download is over.
// Without a write-ahead log a long reader would keep the hub from writing, then
// the connection of the hub has to do.
func besideSQLite(ctx context.Context, db *gorm.DB) (*gorm.DB, func(), error) {
	same := func() {}
	var mode, path string
	if err := db.WithContext(ctx).Raw("PRAGMA journal_mode").Scan(&mode).Error; err != nil {
		return nil, nil, err
	}
	if err := db.WithContext(ctx).Raw("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&path).Error; err != nil {
		return nil, nil, err
	}
	if !strings.EqualFold(mode, "wal") || path == "" || strings.ContainsAny(path, "?#") {
		return db, same, nil
	}
	reader, err := gorm.Open(sqlite.Open(path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)"), &gorm.Config{Logger: db.Logger})
	if err != nil {
		return nil, nil, err
	}
	pool, err := reader.DB()
	if err != nil {
		return nil, nil, err
	}
	pool.SetMaxOpenConns(1)
	return reader, func() { _ = pool.Close() }, nil
}

func dumpTable(tx *gorm.DB, table string, emit func(string, Row) error) error {
	rows, err := tx.Table(table).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		values := make([]any, len(columns))
		targets := make([]any, len(columns))
		for i := range values {
			targets[i] = &values[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return err
		}
		row := make(Row, len(columns))
		for i, column := range columns {
			row[column] = values[i]
		}
		if err := emit(table, row); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ErrNewerDump is returned for data from a version that this one does not know.
var ErrNewerDump = errors.New("the backup was made by a newer version")

// Load replaces everything in the database with the records from next, which
// returns io.EOF at the end. It happens completely or not at all. Migrations
// that the data has not seen run afterwards.
func Load(ctx context.Context, db *gorm.DB, applied []string, next func() (table string, row Row, err error)) error {
	for _, id := range applied {
		if !slices.ContainsFunc(migrations, func(m Migration) bool { return m.ID == id }) {
			return fmt.Errorf("%w (%s)", ErrNewerDump, id)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		return err
	}
	tables, err := schemas(db)
	if err != nil {
		return err
	}
	byName := make(map[string]loadTable, len(tables))
	for _, table := range tables {
		columns, err := columnsOf(db.WithContext(ctx), table.Table)
		if err != nil {
			return err
		}
		byName[table.Table] = loadTable{schema: table, columns: columns}
	}

	err = withoutSQLiteForeignKeys(ctx, db, func() error {
		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := clearTables(tx, tables); err != nil {
				return err
			}
			for {
				name, row, err := next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					return err
				}
				table, known := byName[name]
				if !known {
					continue
				}
				if err := insertRow(ctx, tx, table, row); err != nil {
					return fmt.Errorf("write %s: %w", name, err)
				}
			}
			if err := continueSequences(tx, byName); err != nil {
				return err
			}
			return tx.Where("id NOT IN ?", append([]string{""}, applied...)).Delete(&SchemaMigration{}).Error
		})
	})
	if err != nil {
		return err
	}
	return Migrate(ctx, db)
}

func clearTables(tx *gorm.DB, tables []*schema.Schema) error {
	if tx.Dialector.Name() == "postgres" {
		names := make([]string, 0, len(tables))
		for _, table := range tables {
			names = append(names, tx.Statement.Quote(table.Table))
		}
		return tx.Exec("TRUNCATE " + strings.Join(names, ", ")).Error
	}
	for _, table := range slices.Backward(tables) {
		if err := tx.Exec("DELETE FROM " + tx.Statement.Quote(table.Table)).Error; err != nil {
			return err
		}
	}
	return nil
}

// loadTable knows the columns a table really has. A database from an early
// version can differ from what the models say.
type loadTable struct {
	schema  *schema.Schema
	columns []string
}

func columnsOf(db *gorm.DB, table string) ([]string, error) {
	rows, err := db.Table(table).Where("1 = 0").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return rows.Columns()
}

func insertRow(ctx context.Context, tx *gorm.DB, table loadTable, row Row) error {
	record := reflect.New(table.schema.ModelType).Elem()
	columns := make([]string, 0, len(table.columns))
	values := make([]any, 0, len(table.columns))
	for _, name := range table.columns {
		field := table.schema.FieldsByDBName[name]
		value, present := row[name]
		switch {
		case field == nil:
			continue
		case present:
			if err := field.Set(ctx, record, value); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		case field.HasDefaultValue && field.DefaultValueInterface != nil:
			if err := field.Set(ctx, record, field.DefaultValueInterface); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		case field.HasDefaultValue:
			continue
		}
		stored, _ := field.ValueOf(ctx, record)
		if text, ok := stored.(string); ok && tx.Dialector.Name() == "postgres" {
			stored = storableText(text)
		}
		columns = append(columns, tx.Statement.Quote(name))
		values = append(values, stored)
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", ")
	return tx.Exec("INSERT INTO "+tx.Statement.Quote(table.schema.Table)+" ("+strings.Join(columns, ", ")+") VALUES ("+marks+")", values...).Error
}

// continueSequences makes new records continue after the restored ones. SQLite
// does that by itself.
func continueSequences(tx *gorm.DB, tables map[string]loadTable) error {
	if tx.Dialector.Name() != "postgres" {
		return nil
	}
	for name, table := range tables {
		field := table.schema.PrioritizedPrimaryField
		if field == nil || !field.AutoIncrement || !slices.Contains(table.columns, field.DBName) {
			continue
		}
		quoted, column := tx.Statement.Quote(name), tx.Statement.Quote(field.DBName)
		if err := tx.Exec(fmt.Sprintf("SELECT setval(pg_get_serial_sequence(?, ?), COALESCE(MAX(%s), 0) + 1, false) FROM %s", column, quoted), name, field.DBName).Error; err != nil {
			return fmt.Errorf("continue numbering of %s: %w", name, err)
		}
	}
	return nil
}

// Snapshot copies a SQLite database into a file while the hub is running.
func Snapshot(ctx context.Context, db *gorm.DB, path string) error {
	if db.Dialector.Name() != "sqlite" {
		return errors.New("only SQLite databases can be copied into a file")
	}
	temporary := path + ".part"
	_ = os.Remove(temporary)
	if err := db.WithContext(ctx).Exec("VACUUM INTO ?", temporary).Error; err != nil {
		_ = os.Remove(temporary)
		return err
	}
	if err := os.Chmod(temporary, 0o600); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

// SnapshotBeforeMigration keeps a copy next to the database when an update is
// about to change it. Only the last few are kept.
func SnapshotBeforeMigration(ctx context.Context, db *gorm.DB, databasePath string, now time.Time) (string, error) {
	if db.Dialector.Name() != "sqlite" || !db.Migrator().HasTable(&SchemaMigration{}) {
		return "", nil
	}
	pending, err := Pending(ctx, db)
	if err != nil || len(pending) == 0 {
		return "", err
	}
	path := databasePath + ".before-" + now.UTC().Format(snapshotStamp)
	if err := Snapshot(ctx, db, path); err != nil {
		return "", err
	}
	return path, dropOldSnapshots(databasePath, 3)
}

// PutBackSnapshot returns to the copy that an update made, if there is one from
// after since. The hub must not be running. What it replaces stays as .failed.
func PutBackSnapshot(databasePath string, since time.Time) error {
	names, err := filepath.Glob(globEscape(databasePath) + ".before-*")
	if err != nil || len(names) == 0 {
		return err
	}
	slices.Sort(names)
	i := slices.IndexFunc(names, func(name string) bool {
		made, err := time.Parse(snapshotStamp, strings.TrimPrefix(name, databasePath+".before-"))
		return err == nil && !made.Before(since.UTC().Truncate(time.Second))
	})
	if i < 0 {
		return nil
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Rename(databasePath+suffix, databasePath+".failed"+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return os.Rename(names[i], databasePath)
}

const snapshotStamp = "20060102-150405"

func dropOldSnapshots(databasePath string, keep int) error {
	names, err := filepath.Glob(globEscape(databasePath) + ".before-*")
	if err != nil || len(names) <= keep {
		return err
	}
	slices.Sort(names)
	for _, name := range names[:len(names)-keep] {
		if err := os.Remove(name); err != nil {
			return err
		}
	}
	return nil
}

func globEscape(path string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(path)
}
