package store

import (
	"path/filepath"
	"testing"

	"portlyn/internal/config"
)

func TestAVariableThatIsNotSetDecidesNothing(t *testing.T) {
	cfg := config.Config{DatabaseDriver: "sqlite", DatabasePath: filepath.Join(t.TempDir(), "portlyn.db"), FrontendBaseURL: "http://old.example.com"}
	db, err := NewDatabase(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	settings := NewAppSettingsStore(db)
	settings.SetDataEncryptionSecrets([]string{"a-secret-that-is-long-enough-for-tests"})
	if err := settings.SeedDefaults(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}

	cfg.RequireMFAForAdmins, cfg.RequireMFAForAdminsDefault = true, true
	if drifts, err := settings.DetectEnvDrift(t.Context(), cfg); err != nil || len(drifts) != 0 {
		t.Fatalf("a default is reported as a difference: %+v %v", drifts, err)
	}
	cfg.FrontendBaseURL = "http://new.example.com"
	if _, err := settings.SyncFromEnv(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if current, err := settings.Get(t.Context()); err != nil || current.RequireMFAForAdmins || current.FrontendBaseURL != "http://new.example.com" {
		t.Fatalf("%+v %v", current, err)
	}
	cfg.RequireMFAForAdminsDefault = false
	if drifts, err := settings.DetectEnvDrift(t.Context(), cfg); err != nil || len(drifts) != 1 {
		t.Fatalf("a set variable is not reported: %+v %v", drifts, err)
	}
	sqlDB, _ := db.DB()
	_ = sqlDB.Close()
}
