package store

import (
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"portlyn/internal/domain"
)

var signInProviderColumns = []struct {
	model any
	field string
}{
	{&domain.User{}, "AwaitingApproval"},
	{&domain.GroupMembership{}, "ProviderID"},
	{&domain.LoginToken{}, "ProviderID"},
	{&domain.Session{}, "ProviderID"},
}

var migration0023 = Migration{
	ID: "0023_sign_in_providers",
	Up: func(db *gorm.DB) error {
		for _, table := range []any{&domain.SignInProvider{}, &domain.UserIdentity{}} {
			if db.Migrator().HasTable(table) {
				continue
			}
			if err := db.Migrator().CreateTable(table); err != nil {
				return err
			}
		}
		for _, column := range signInProviderColumns {
			if db.Migrator().HasColumn(column.model, column.field) {
				continue
			}
			if err := db.Migrator().AddColumn(column.model, column.field); err != nil {
				return err
			}
		}
		if !db.Migrator().HasIndex(&domain.GroupMembership{}, "ProviderID") {
			if err := db.Migrator().CreateIndex(&domain.GroupMembership{}, "ProviderID"); err != nil {
				return err
			}
		}
		return moveSingleProvider(db)
	},
	Down: func(db *gorm.DB) error {
		if db.Migrator().HasIndex(&domain.GroupMembership{}, "ProviderID") {
			if err := db.Migrator().DropIndex(&domain.GroupMembership{}, "ProviderID"); err != nil {
				return err
			}
		}
		for _, column := range signInProviderColumns {
			if err := db.Migrator().DropColumn(column.model, column.field); err != nil {
				return err
			}
		}
		return db.Migrator().DropTable(&domain.UserIdentity{}, &domain.SignInProvider{})
	},
}

// moveSingleProvider keeps everybody signed in who came through the one provider
// that the settings had room for.
func moveSingleProvider(db *gorm.DB) error {
	var settings domain.AppSettings
	if err := db.Limit(1).Find(&settings).Error; err != nil || strings.TrimSpace(settings.OIDCIssuerURL) == "" {
		return err
	}
	provider := providerFromSettings(&settings)
	if err := db.Create(provider).Error; err != nil {
		return err
	}
	var users []domain.User
	if err := db.Select("id", "email", "auth_provider_ref", "last_login_at").
		Where("auth_provider = ? AND auth_provider_ref <> ''", domain.AuthProviderOIDC).Order("id").Find(&users).Error; err != nil {
		return err
	}
	for _, user := range users {
		identity := domain.UserIdentity{UserID: user.ID, ProviderID: provider.ID, Subject: user.AuthProviderRef, Email: user.Email, LastUsedAt: user.LastLoginAt}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&identity).Error; err != nil {
			return err
		}
	}
	return db.Model(&domain.Session{}).
		Where("user_id IN (?)", db.Model(&domain.UserIdentity{}).Select("user_id")).
		Update("provider_id", provider.ID).Error
}

func providerFromSettings(settings *domain.AppSettings) *domain.SignInProvider {
	provider := &domain.SignInProvider{
		Name:                 strings.TrimSpace(settings.OIDCProviderLabel),
		Kind:                 guessProviderKind(settings.OIDCIssuerURL),
		Enabled:              settings.OIDCEnabled,
		IssuerURL:            strings.TrimSpace(settings.OIDCIssuerURL),
		ClientID:             strings.TrimSpace(settings.OIDCClientID),
		ClientSecret:         settings.OIDCClientSecret,
		RedirectURL:          strings.TrimSpace(settings.OIDCRedirectURL),
		Newcomers:            domain.NewcomersEverybody,
		EmailDomains:         settings.OIDCAllowedEmailDomains,
		LinkByEmail:          settings.OIDCAllowEmailLinking,
		RequireVerifiedEmail: settings.OIDCRequireVerifiedEmail,
		GroupsClaim:          strings.TrimSpace(settings.OIDCAdminRoleClaimPath),
	}
	if provider.ClientID == "" || strings.TrimSpace(provider.ClientSecret) == "" {
		provider.Enabled = false
	}
	if provider.Name == "" {
		provider.Name = "SSO"
	}
	if name := []rune(provider.Name); len(name) > 64 {
		provider.Name = string(name[:64])
	}
	if provider.RedirectURL == strings.TrimRight(strings.TrimSpace(settings.FrontendBaseURL), "/")+domain.SignInCallbackPath {
		provider.RedirectURL = ""
	}
	if len(provider.EmailDomains) > 0 {
		provider.Newcomers = domain.NewcomersDomains
	}
	if value := strings.TrimSpace(settings.OIDCAdminRoleValue); value != "" {
		provider.AdminValues = domain.JSONStringSlice{value}
	}
	return provider
}

func guessProviderKind(issuer string) string {
	for _, known := range []struct{ part, kind string }{
		{"//accounts.google.com", domain.ProviderKindGoogle},
		{"//login.microsoftonline.com/", domain.ProviderKindMicrosoft},
		{"/application/o/", domain.ProviderKindAuthentik},
		{"/realms/", domain.ProviderKindKeycloak},
		{"/oauth2/openid/", domain.ProviderKindKanidm},
	} {
		if strings.Contains(issuer, known.part) {
			return known.kind
		}
	}
	return domain.ProviderKindOther
}
