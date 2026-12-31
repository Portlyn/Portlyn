package store

import (
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestMFAForAdminsIsNotReadEveryTime(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := t.Context()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	settings := NewAppSettingsStore(db)
	expect := func(want bool, when string) {
		t.Helper()
		if got, err := settings.RequiresMFAForAdmins(ctx); err != nil || got != want {
			t.Errorf("%s: %v %v", when, got, err)
		}
	}
	expect(false, "without settings")
	if err := settings.Upsert(ctx, &domain.AppSettings{RequireMFAForAdmins: true}); err != nil {
		t.Fatal(err)
	}
	expect(true, "saved here")
	if err := db.Exec("UPDATE app_settings SET require_mfa_for_admins = ?", false).Error; err != nil {
		t.Fatal(err)
	}
	expect(true, "just read")
	settings.adminMFA.Load().read = time.Now().Add(-adminMFALifetime)
	expect(false, "saved by another hub")

	settings.adminMFA.Store(nil)
	if err := db.Exec("DROP TABLE app_settings").Error; err != nil {
		t.Fatal(err)
	}
	if _, err := settings.RequiresMFAForAdmins(ctx); err == nil {
		t.Error("settings that cannot be read count as no MFA")
	}
}
