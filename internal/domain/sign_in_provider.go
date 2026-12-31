package domain

import (
	"database/sql/driver"
	"encoding/json"
	"slices"
	"time"
)

const (
	ProviderKindGoogle    = "google"
	ProviderKindMicrosoft = "microsoft"
	ProviderKindGitHub    = "github"
	ProviderKindAuthentik = "authentik"
	ProviderKindAuthelia  = "authelia"
	ProviderKindKeycloak  = "keycloak"
	ProviderKindPocketID  = "pocketid"
	ProviderKindZitadel   = "zitadel"
	ProviderKindKanidm    = "kanidm"
	ProviderKindOther     = "other"
)

// Who can sign in through a provider without having an account already.
const (
	NewcomersNobody    = "nobody"
	NewcomersDomains   = "domains"
	NewcomersEverybody = "everybody"
)

// SignInCallbackPath is the page of the dashboard that providers send people back to.
const SignInCallbackPath = "/oidc/callback"

// SignInProvider is a place other than Portlyn where people prove who they are.
type SignInProvider struct {
	ID                   uint             `gorm:"primaryKey" json:"id"`
	Name                 string           `gorm:"uniqueIndex;size:64;not null" json:"name"`
	Kind                 string           `gorm:"size:32;not null" json:"kind"`
	Enabled              bool             `gorm:"not null" json:"enabled"`
	IssuerURL            string           `gorm:"size:512;not null" json:"issuer_url"`
	ClientID             string           `gorm:"size:255;not null" json:"client_id"`
	ClientSecret         string           `gorm:"type:text" json:"-"`
	RedirectURL          string           `gorm:"size:512" json:"-"` // only from before the address was derived from the dashboard
	EndSessionURL        string           `gorm:"size:1024" json:"-"`
	AllowPrivateAddress  bool             `gorm:"not null" json:"allow_private_address"`
	Newcomers            string           `gorm:"size:16;not null" json:"newcomers"`
	EmailDomains         JSONStringSlice  `gorm:"type:text;not null" json:"email_domains"`
	ApproveNewcomers     bool             `gorm:"not null" json:"approve_newcomers"`
	LinkByEmail          bool             `gorm:"not null" json:"link_by_email"`
	RequireVerifiedEmail bool             `gorm:"not null" json:"require_verified_email"`
	GroupsClaim          string           `gorm:"size:255" json:"groups_claim"`
	AdminValues          JSONStringSlice  `gorm:"type:text;not null" json:"admin_values"`
	GroupMappings        GroupMappingList `gorm:"type:text;not null" json:"group_mappings"`
	SeenValues           ClaimValues      `gorm:"type:text;not null" json:"seen_values"`
	LastTestedAt         *time.Time       `json:"last_tested_at"`
	LastTestResult       string           `gorm:"size:64" json:"last_test_result"`
	CreatedAt            time.Time        `json:"created_at"`
	UpdatedAt            time.Time        `json:"updated_at"`
}

// UserIdentity connects an account with the same person at a provider.
type UserIdentity struct {
	ID         uint       `gorm:"primaryKey" json:"id"`
	UserID     uint       `gorm:"not null;uniqueIndex:idx_user_identity_user" json:"user_id"`
	ProviderID uint       `gorm:"not null;uniqueIndex:idx_user_identity_user;uniqueIndex:idx_user_identity_subject" json:"provider_id"`
	Subject    string     `gorm:"size:255;not null;uniqueIndex:idx_user_identity_subject" json:"-"`
	Email      string     `gorm:"size:255" json:"email"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// GroupMapping puts people with any of the values into a group.
type GroupMapping struct {
	GroupID uint            `json:"group_id"`
	Values  JSONStringSlice `json:"values"`
}

type GroupMappingList []GroupMapping

func (s GroupMappingList) Value() (driver.Value, error) {
	if len(s) == 0 {
		return "[]", nil
	}
	bytes, err := json.Marshal(s)
	return string(bytes), err
}

func (s *GroupMappingList) Scan(value any) error {
	*s = GroupMappingList{}
	if value == nil {
		return nil
	}
	return scanJSONValue(value, s)
}

// ClaimValues holds the lists found in the claims of a test, by their path.
type ClaimValues map[string][]string

func (s ClaimValues) Value() (driver.Value, error) {
	if len(s) == 0 {
		return "{}", nil
	}
	bytes, err := json.Marshal(s)
	return string(bytes), err
}

func (s *ClaimValues) Scan(value any) error {
	*s = ClaimValues{}
	if value == nil {
		return nil
	}
	return scanJSONValue(value, s)
}

// ProviderIDs reads which providers a service offers. None means all of them.
func ProviderIDs(config JSONObject) []uint {
	var ids []uint
	switch raw := config["provider_ids"].(type) {
	case []uint:
		return raw
	case []any:
		for _, entry := range raw {
			switch id := entry.(type) {
			case float64:
				ids = append(ids, uint(id))
			case json.Number:
				if value, err := id.Int64(); err == nil && value > 0 {
					ids = append(ids, uint(value))
				}
			}
		}
	}
	return ids
}

// ProviderAccepted tells whether one of the providers is good enough for a
// service that only accepts single sign-on. Chosen providers that are gone let
// nobody in.
func ProviderAccepted(config JSONObject, providers ...uint) bool {
	wanted := ProviderIDs(config)
	if len(wanted) == 0 {
		return len(providers) > 0
	}
	return slices.ContainsFunc(providers, func(id uint) bool { return slices.Contains(wanted, id) })
}
