package store

import (
	"strings"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

var sharedLinksMigration = Migration{
	ID: "0015_shared_links",
	Up: func(db *gorm.DB) error {
		for _, table := range []any{&domain.SharedLink{}, &domain.Visit{}} {
			if db.Migrator().HasTable(table) {
				continue
			}
			if err := db.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
		return moveMagicLinks(db)
	},
	Down: func(db *gorm.DB) error {
		return db.Migrator().DropTable(&domain.Visit{}, &domain.SharedLink{})
	},
}

// moveMagicLinks keeps links from earlier versions working until their own end.
// They were for one person each.
func moveMagicLinks(db *gorm.DB) error {
	var tokens []domain.LoginToken
	if err := db.Where("scope = ? AND service_id IS NOT NULL AND used_at IS NULL AND expires_at > ?", domain.LoginTokenScopeMagicLink, time.Now().UTC()).
		Find(&tokens).Error; err != nil {
		return err
	}
	for _, token := range tokens {
		hash := strings.TrimSpace(token.Token)
		if !sha256HexPattern.MatchString(hash) {
			hash = hashLoginToken(hash)
		}
		expiresAt := token.ExpiresAt.UTC()
		link := domain.SharedLink{ServiceID: *token.ServiceID, Name: token.Email, TokenHash: hash, MaxUses: 1, ExpiresAt: &expiresAt, CreatedAt: token.CreatedAt}
		if err := db.Create(&link).Error; err != nil {
			return err
		}
	}
	return db.Where("scope = ?", domain.LoginTokenScopeMagicLink).Delete(&domain.LoginToken{}).Error
}
