package store

import (
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestLanguagesKeepExistingAccountsAndSettings(t *testing.T) {
	checkLanguages(t, newMigrationTestDB(t))
}

func TestPostgresLanguagesKeepExistingAccountsAndSettings(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	checkLanguages(t, db)
}

func checkLanguages(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := languages.Down(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Omit("Language").Create(&domain.User{Email: "old@example.com", Role: domain.RoleViewer}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Omit("AuthTexts").Create(&domain.AppSettings{AuthLoginTitle: "Hello"}).Error; err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := languages.Up(db); err != nil {
			t.Fatal(err)
		}
	}
	var user domain.User
	var settings domain.AppSettings
	if err := db.First(&user).Error; err != nil || user.Language != "" {
		t.Fatalf("%+v %v", user, err)
	}
	if err := db.First(&settings).Error; err != nil || settings.AuthLoginTitle != "Hello" || len(settings.AuthTexts) != 0 {
		t.Fatalf("%v %v", settings.AuthTexts, err)
	}
}
