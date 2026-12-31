package domain

import (
	"slices"
	"time"
)

const (
	AccessThroughRole  = "role"
	AccessThroughGroup = "group"
	AccessDirect       = "direct"
)

// AccessThrough tells what lets a user in where only some people are allowed.
// It is empty when nothing does. API tokens never count as the person who made
// them.
func (p AccessPolicy) AccessThrough(user *User, groupIDs []uint) string {
	switch {
	case user == nil:
		return ""
	case slices.Contains(p.AllowedRoles, user.Role):
		return AccessThroughRole
	case slices.ContainsFunc(p.AllowedGroups, func(id uint) bool { return slices.Contains(groupIDs, id) }):
		return AccessThroughGroup
	case user.ID != 0 && !user.ViaAPIToken && slices.Contains(p.AllowedUsers, user.ID):
		return AccessDirect
	}
	return ""
}

// LimitedToPeople is true where naming one more person makes a difference.
func (p AccessPolicy) LimitedToPeople(method string) bool {
	return p.AccessMode == AccessModeRestricted && (method == AccessMethodSession || method == AccessMethodOIDCOnly)
}

// AlsoFor adds the people a service names itself to the policy of its group.
func (p AccessPolicy) AlsoFor(users JSONUintSlice) AccessPolicy {
	all := slices.Concat(p.AllowedUsers, users)
	slices.Sort(all)
	p.AllowedUsers = slices.Compact(all)
	return p
}

// Invitation is an account that waits for its person. The token is only known
// to whoever has the link.
type Invitation struct {
	ID          uint          `gorm:"primaryKey" json:"id"`
	Name        string        `gorm:"size:255;not null;default:''" json:"name"`
	Email       string        `gorm:"size:255;index;not null;default:''" json:"email"`
	Role        string        `gorm:"size:32;not null;default:viewer" json:"role"`
	GroupIDs    JSONUintSlice `gorm:"type:text;not null;default:'[]'" json:"group_ids"`
	ServiceIDs  JSONUintSlice `gorm:"type:text;not null;default:'[]'" json:"service_ids"`
	TokenHash   string        `gorm:"uniqueIndex;size:128;not null" json:"-"`
	ExpiresAt   time.Time     `gorm:"not null" json:"expires_at"`
	CreatedByID *uint         `gorm:"index" json:"created_by_id"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
}

// AccessRequest is the wish of a user to get into a service. A refused one is
// kept for a while, so that the same wish does not come back at once.
type AccessRequest struct {
	ID        uint       `gorm:"primaryKey" json:"id"`
	UserID    uint       `gorm:"uniqueIndex:idx_access_requests_user_service;not null" json:"user_id"`
	ServiceID uint       `gorm:"uniqueIndex:idx_access_requests_user_service;index;not null" json:"service_id"`
	RefusedAt *time.Time `json:"refused_at"`
	CreatedAt time.Time  `json:"created_at"`
}
