package store

import (
	"context"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

// RedeemRescue uses up the token and clears everything that could still keep
// this admin out. It happens completely or not at all.
func (s *LoginTokenStore) RedeemRescue(ctx context.Context, tokenID, userID uint, passwordHash string, now time.Time) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := NewLoginTokenStore(tx).MarkUsed(ctx, tokenID, now); err != nil {
			return err
		}
		if err := NewUserStore(tx).UpdateColumns(ctx, userID, map[string]any{
			"password_hash":              passwordHash,
			"must_change_password":       false,
			"active":                     true,
			"awaiting_approval":          false,
			"mfa_enabled":                false,
			"mfa_secret":                 "",
			"mfa_pending_secret":         "",
			"mfa_recovery_codes":         domain.JSONStringSlice{},
			"mfa_pending_recovery_codes": domain.JSONStringSlice{},
		}); err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&domain.UserCredential{}).Error; err != nil {
			return err
		}
		if err := NewSessionStore(tx).RevokeByUser(ctx, userID, now); err != nil {
			return err
		}
		return tx.Model(&domain.AppSettings{}).Where("id = ?", appSettingsSingletonID).Update("local_login_disabled", false).Error
	})
}
