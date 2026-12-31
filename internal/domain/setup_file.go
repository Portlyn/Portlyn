package domain

// SetupFileEntry marks what comes from the setup file. Settings have a key
// instead of the ID of a record.
type SetupFileEntry struct {
	ID       uint   `gorm:"primaryKey" json:"-"`
	Section  string `gorm:"size:32;not null;uniqueIndex:idx_setup_file_entries_target" json:"section"`
	TargetID uint   `gorm:"not null;uniqueIndex:idx_setup_file_entries_target" json:"id,omitempty"`
	Key      string `gorm:"size:64;not null;uniqueIndex:idx_setup_file_entries_target" json:"key,omitempty"`
	File     string `gorm:"size:255;not null" json:"-"`
}
