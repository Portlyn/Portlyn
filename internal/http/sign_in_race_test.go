package http

import (
	stdhttp "net/http"
	"testing"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func TestASignInLosesAgainstANewPassword(t *testing.T) {
	for change, status := range map[string]int{
		"password_hash = 'other'": stdhttp.StatusUnauthorized,
		"active = false":          stdhttp.StatusForbidden,
	} {
		h := newPeopleHub(t)
		user, _ := addUser(t, h.Server, "lena@example.com", domain.RoleViewer)
		hash, err := cheapHash("correct horse")
		if err != nil {
			t.Fatal(err)
		}
		if err := h.db.Model(user).Update("password_hash", hash).Error; err != nil {
			t.Fatal(err)
		}
		// The change lands after the old password was found to be right.
		if err := h.db.Callback().Create().Before("gorm:create").Register("test:race", func(tx *gorm.DB) {
			if tx.Statement.Table == "sessions" {
				if err := tx.Session(&gorm.Session{NewDB: true}).Exec("UPDATE users SET "+change+" WHERE id = ?", user.ID).Error; err != nil {
					t.Error(err)
				}
			}
		}); err != nil {
			t.Fatal(err)
		}
		h.want(status, "POST", "/auth/login", map[string]any{"email": user.Email, "password": "correct horse"}, "", nil)
		var open int64
		if err := h.db.Model(&domain.Session{}).Where("user_id = ? AND revoked_at IS NULL", user.ID).Count(&open).Error; err != nil || open != 1 {
			t.Errorf("%s: %d sessions, only the one from before should be there: %v", change, open, err)
		}
	}
}
