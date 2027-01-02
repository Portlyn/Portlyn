package store

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func fillDatabase(t *testing.T, db *gorm.DB) (service, user uint) {
	t.Helper()
	when := time.Date(2026, 12, 31, 1, 2, 3, 456000000, time.UTC)
	person := domain.User{Email: "lena@example.com", PasswordHash: "hash", Role: domain.RoleAdmin, Active: false, MFAEnabled: true}
	mustCreate(t, db, &person)
	site := domain.Domain{Name: "example.com", Type: "root", IPAllowlist: domain.JSONStringSlice{"10.0.0.0/8"}}
	mustCreate(t, db, &site)
	node := domain.Node{Name: "nas", LastHeartbeatAt: &when}
	mustCreate(t, db, &node)
	group := domain.ServiceGroup{Name: "media", DefaultAccessPolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic}}
	mustCreate(t, db, &group)
	item := domain.Service{
		Name: "app", DomainID: site.ID, Path: "/", TargetURL: "http://127.0.0.1:80", TLSMode: "offload", AuthPolicy: "authenticated", Enabled: true, NodeID: &node.ID,
		ServiceGroups: []domain.ServiceGroup{group}, AccessMethodConfig: domain.JSONObject{"hint": "wedding"}, LastDeployedAt: &when,
		AccessWindows: domain.AccessWindowList{{DaysOfWeek: []string{"monday"}, StartTime: "09:00", EndTime: "18:00"}},
	}
	mustCreate(t, db, &item)
	if err := db.Model(&item).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	mustCreate(t, db, &domain.Session{UserID: person.ID, ExpiresAt: when})
	mustCreate(t, db, &domain.DistributedKV{Bucket: "certmagic", Key: "a/b", Value: []byte{0, 1, 2, 255}, ModifiedAt: when})
	return item.ID, person.ID
}

func collect(t *testing.T, db *gorm.DB) (rows []Row, tables []string) {
	t.Helper()
	if err := Dump(context.Background(), db, func(table string, row Row) error {
		rows, tables = append(rows, row), append(tables, table)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return rows, tables
}

func replay(rows []Row, tables []string) func() (string, Row, error) {
	position := -1
	return func() (string, Row, error) {
		if position++; position >= len(rows) {
			return "", nil, io.EOF
		}
		return tables[position], rows[position], nil
	}
}

func TestADumpBringsEverythingBack(t *testing.T) {
	ctx := context.Background()
	source := newMigrationTestDB(t)
	if err := Migrate(ctx, source); err != nil {
		t.Fatal(err)
	}
	serviceID, userID := fillDatabase(t, source)
	rows, tables := collect(t, source)
	applied, err := AppliedMigrations(ctx, source)
	if err != nil {
		t.Fatal(err)
	}

	target := newMigrationTestDB(t)
	if err := Migrate(ctx, target); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, target, &domain.User{Email: "old@example.com", PasswordHash: "x", Role: domain.RoleViewer, Active: true})
	if err := Load(ctx, target, applied, replay(rows, tables)); err != nil {
		t.Fatal(err)
	}

	service, err := NewServiceStore(target).GetByID(ctx, serviceID)
	if err != nil {
		t.Fatal(err)
	}
	if service.Enabled || service.Domain.Name != "example.com" || service.Node.Name != "nas" || len(service.ServiceGroups) != 1 ||
		service.AccessMethodConfig["hint"] != "wedding" || service.AccessWindows[0].StartTime != "09:00" || service.LastDeployedAt.UnixMilli() != 1798678923456 {
		t.Fatalf("%+v", service)
	}
	users, err := NewUserStore(target).List(ctx)
	if err != nil || len(users) != 1 || users[0].ID != userID || users[0].Active || !users[0].MFAEnabled {
		t.Fatalf("%+v, %v", users, err)
	}
	var kv domain.DistributedKV
	if err := target.First(&kv).Error; err != nil || !slices.Equal(kv.Value, []byte{0, 1, 2, 255}) {
		t.Fatalf("%v, %v", kv.Value, err)
	}
	fresh := domain.User{Email: "new@example.com", PasswordHash: "x", Role: domain.RoleViewer, Active: true}
	mustCreate(t, target, &fresh)
	if fresh.ID <= userID {
		t.Fatalf("new records reuse the number %d", fresh.ID)
	}
}

func TestADumpCoversEveryTable(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	covered, err := schemas(db)
	if err != nil {
		t.Fatal(err)
	}
	names := slices.Clone(notDumped)
	for _, table := range covered {
		names = append(names, table.Table)
	}
	existing, err := db.Migrator().GetTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range existing {
		if !slices.Contains(names, table) {
			t.Errorf("the table %s is missing in backups", table)
		}
	}
}

func TestAFailedLoadChangesNothing(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	fillDatabase(t, db)
	broken := func() (string, Row, error) { return "", nil, io.ErrUnexpectedEOF }
	if err := Load(ctx, db, nil, broken); err == nil {
		t.Fatal("a cut off file was accepted")
	}
	if users, _ := NewUserStore(db).List(ctx); len(users) != 1 {
		t.Fatalf("%d users left", len(users))
	}
	if err := Load(ctx, db, []string{"9999_future"}, replay(nil, nil)); err == nil {
		t.Fatal("data from a newer version was accepted")
	}
}

func TestSnapshotsAreMadeBeforeMigrationsOnly(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	path := filepath.Join(t.TempDir(), "portlyn[1].db")
	at := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	if made, err := SnapshotBeforeMigration(ctx, db, path, at); err != nil || made != "" {
		t.Fatalf("a new database needs no copy: %q %v", made, err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if made, err := SnapshotBeforeMigration(ctx, db, path, at); err != nil || made != "" {
		t.Fatalf("nothing to migrate: %q %v", made, err)
	}
	if err := db.Where("id = ?", migrations[len(migrations)-1].ID).Delete(&SchemaMigration{}).Error; err != nil {
		t.Fatal(err)
	}
	for i := range 5 {
		made, err := SnapshotBeforeMigration(ctx, db, path, at.Add(time.Duration(i)*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(made); err != nil || info.Mode().Perm() != 0o600 || info.Size() == 0 {
			t.Fatalf("%v %v", info, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 3 {
		t.Fatalf("%d copies kept", len(entries))
	}
}

func TestPutBackSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "portlyn.db")
	started := time.Date(2026, 12, 31, 12, 0, 30, 500, time.UTC)
	files := map[string]string{
		path: "new", path + "-wal": "new log",
		path + ".before-20261230-120000": "last month",
		path + ".before-20261231-120030": "right before",
	}
	for name, content := range files {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := PutBackSnapshot(path, started); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{path: "right before", path + ".failed": "new", path + ".failed-wal": "new log", path + "-wal": ""} {
		if content, _ := os.ReadFile(name); string(content) != want {
			t.Errorf("%s: %q", filepath.Base(name), content)
		}
	}
	if err := PutBackSnapshot(path, started.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if content, _ := os.ReadFile(path); string(content) != "right before" {
		t.Errorf("an old copy was used: %q", content)
	}
}

// The hub has a single connection to SQLite. A slow download must not keep it.
func TestADumpDoesNotHoldUpTheHub(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	mustCreate(t, db, &domain.Group{Name: "family"})
	rows := 0
	err := Dump(t.Context(), db, func(table string, _ Row) error {
		if table != "groups" {
			return nil
		}
		rows++
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		return db.WithContext(ctx).Create(&domain.Group{Name: "friends"}).Error
	})
	if err != nil {
		t.Fatalf("writing during a dump: %v", err)
	}
	if rows != 1 {
		t.Fatalf("%d groups in the dump, want the one from its beginning", rows)
	}
}
