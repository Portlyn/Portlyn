package domain

import "time"

const (
	MonitorKindService     = "service"
	MonitorKindTarget      = "target"
	MonitorKindNode        = "node"
	MonitorKindCertificate = "certificate"
	MonitorKindUpdate      = "update"
	MonitorKindBackup      = "backup"
	MonitorKindTraffic     = "traffic"
)

// MonitorState is what the last check of a service, node or certificate found.
type MonitorState struct {
	ID       uint   `gorm:"primaryKey"`
	Kind     string `gorm:"size:16;not null;uniqueIndex:idx_monitor_states_target"`
	TargetID uint   `gorm:"not null;uniqueIndex:idx_monitor_states_target"`
	OK       bool   `gorm:"not null"`
	// Down is set once people were told about it, and Since when it began.
	Down      bool      `gorm:"not null"`
	Failures  int       `gorm:"not null"`
	Since     time.Time `gorm:"not null"`
	Reason    string    `gorm:"size:64;not null"`
	Detail    string    `gorm:"type:text;not null"`
	CheckedAt time.Time `gorm:"not null"`
}

// UptimeHour sums up the checks of a service within one hour.
type UptimeHour struct {
	ServiceID uint  `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Hour      int64 `gorm:"primaryKey;autoIncrement:false" json:"hour"`
	Checks    int   `gorm:"not null" json:"checks"`
	Failures  int   `gorm:"not null" json:"failures"`
	LatencyMs int64 `gorm:"not null" json:"latency_ms"`
}
