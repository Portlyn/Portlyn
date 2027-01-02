package domain

import "strconv"

const (
	StartPageEveryone = "everyone"
	StartPageSome     = "some"
)

// StartPage is who finds a port on the own start page. Without a mode nobody
// does.
type StartPage struct {
	StartPage       string        `gorm:"size:16;not null;default:''" json:"start_page"`
	StartPageGroups JSONUintSlice `gorm:"type:text;not null;default:'[]'" json:"start_page_groups"`
	StartPageUsers  JSONUintSlice `gorm:"type:text;not null;default:'[]'" json:"start_page_users"`
}

func (p StartPage) ShownTo(user *User, groupIDs []uint) bool {
	if user == nil || !user.Active || user.ViaAPIToken {
		return false
	}
	switch p.StartPage {
	case StartPageEveryone:
		return true
	case StartPageSome:
		return AccessPolicy{AllowedGroups: p.StartPageGroups, AllowedUsers: p.StartPageUsers}.AccessThrough(user, groupIDs) != ""
	}
	return false
}

// AccountGuestKey stands in for the key of a browser when somebody signed in
// joins. Hashes of real keys never look like this.
func AccountGuestKey(userID uint) string {
	return "account:" + strconv.FormatUint(uint64(userID), 10)
}
