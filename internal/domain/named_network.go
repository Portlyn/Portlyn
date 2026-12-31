package domain

import "time"

const (
	NetworkKindAddresses = "addresses"
	NetworkKindNode      = "node"
	NetworkKindDevices   = "devices"
)

// NamedNetwork stands for addresses wherever a list of addresses is accepted.
// Lists refer to it as network:ID.
type NamedNetwork struct {
	ID        uint            `gorm:"primaryKey" json:"id"`
	Name      string          `gorm:"uniqueIndex;size:255;not null" json:"name"`
	Kind      string          `gorm:"size:32;not null" json:"kind"`
	Addresses JSONStringSlice `gorm:"type:text;not null" json:"addresses"`
	NodeID    *uint           `gorm:"index" json:"node_id"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

const (
	NodeAddressHeartbeat = "heartbeat"
	NodeAddressTunnel    = "tunnel"
)

// NodeAddress is a public address a node was last seen with. Only a node that
// has proven its identity gets here, unlike Node.LastHeartbeatIP.
type NodeAddress struct {
	NodeID  uint      `gorm:"primaryKey;autoIncrement:false" json:"node_id"`
	Source  string    `gorm:"primaryKey;size:16" json:"source"`
	Family  int       `gorm:"primaryKey;autoIncrement:false" json:"family"`
	Address string    `gorm:"size:64;not null" json:"address"`
	Shared  bool      `gorm:"not null" json:"shared"`
	SeenAt  time.Time `gorm:"not null" json:"seen_at"`
}
